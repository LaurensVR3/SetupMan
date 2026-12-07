package iracing

import (
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
	"time"
)

// ibtInfo is what SetupMan reads from one of iRacing's telemetry files (Documents\iRacing\telemetry\*.ibt):
// only the start, the header and the session text, never the samples (files can be hundreds of MB).
type ibtInfo struct {
	Start   time.Time // when the recorded session started
	Laps    int
	Session Map // the session text (track, car, setup values)
}

// readIBT reads the header and the session text of an .ibt file. Same layout as the live data, with the
// "disk sub header" after the header: start date (time_t), start time and end time (seconds), lap count,
// record count.
func readIBT(f io.ReaderAt, size int64) (ibtInfo, error) {
	var info ibtInfo
	head := make([]byte, headerSize+diskHeaderSize)
	if _, err := f.ReadAt(head, 0); err != nil {
		return info, err
	}
	h := parseHeader(head)
	if h.Ver != 2 || h.SessionInfoLen <= 0 || h.SessionInfoLen > 4<<20 || int64(h.SessionInfoOffset+h.SessionInfoLen) > size {
		return info, errors.New("not an iRacing telemetry file")
	}
	date := int64(binary.LittleEndian.Uint64(head[headerSize:]))
	startS := math.Float64frombits(binary.LittleEndian.Uint64(head[headerSize+8:]))
	if date > 0 && date < 1<<40 {
		info.Start = time.Unix(date, 0)
		if startS > 0 && startS < 1e6 {
			info.Start = info.Start.Add(time.Duration(startS * float64(time.Second)))
		}
	}
	info.Laps = i32(head, headerSize+24)
	text := make([]byte, h.SessionInfoLen)
	if _, err := f.ReadAt(text, int64(h.SessionInfoOffset)); err != nil {
		return info, err
	}
	info.Session = ParseYAML(sessionText(text))
	return info, nil
}

// readIBTFile opens an .ibt file and reads it (read-only; the game's telemetry folder is never written, D-160).
func readIBTFile(path string) (ibtInfo, error) {
	f, err := os.Open(path)
	if err != nil {
		return ibtInfo{}, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return ibtInfo{}, err
	}
	return readIBT(f, st.Size())
}
