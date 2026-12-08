package store

// Lap video (spec D-287): the recordings OBS made while SetupMan watched, and where each lap is in
// them. The video files themselves live on disk (SetupMan's video folder); only this metadata is in
// the library.

import (
	"database/sql"
	"path/filepath"
	"strings"
	"time"
)

// Status of a video file.
const (
	VideoRecording = "recording" // OBS is still writing it
	VideoDone      = "done"      // finished and on disk
	VideoMissing   = "missing"   // the file is no longer where it was
	VideoDeleted   = "deleted"   // removed by SetupMan (keep rules, disk limit) or by the user
)

// VideoFile is one recording (or, later, a lap cut out of one).
type VideoFile struct {
	ID        int64     `json:"id"`
	Game      string    `json:"game"`
	SessionID int64     `json:"sessionId,omitempty"`
	Path      string    `json:"path"`
	Owned     bool      `json:"owned"`    // SetupMan started this recording (only those may be removed, D-287)
	Zero      time.Time `json:"zero"`     // wall-clock time of the video's first frame
	EndedAt   time.Time `json:"endedAt"`  // when the recording stopped (zero while recording)
	Status    string    `json:"status"`   // VideoRecording, VideoDone, …
	Kind      string    `json:"kind"`     // "rec" = a whole recording, "clip" = laps cut out of one
	Bytes     int64     `json:"bytes"`    // size on disk when last seen
	SourceID  int64     `json:"sourceId"` // clips: the recording they were cut from
	Delay     int       `json:"delayMs"`  // the user's sync correction for this file (ms, + = video later)
	Format    string    `json:"format"`   // OBS's recording format when it started (e.g. hybrid_mp4)
	OBS       string    `json:"obs"`      // OBS version that recorded it
	Mode      string    `json:"mode"`     // how it was recorded: "" OBS's own recording, "source" Source Record, "scene" game-only scene (D-292)
	Scene     string    `json:"scene"`    // "scene": the scene to show again when it ends
	// Sync: how Delay was found (D-306): "" not yet, "auto" from the game's lap timer on the picture, "hand" set by the
	// user, "none" the lap timer was looked for and not found
	Sync string `json:"sync"`
}

// VideoLap places one recorded lap in a video file.
type VideoLap struct {
	LapID   int64 `json:"lapId"`
	FileID  int64 `json:"fileId"`
	StartMs int64 `json:"startMs"` // video time of the lap's start line crossing
	LapMs   int   `json:"lapMs"`
	Starred bool  `json:"starred"`
}

func ensureVideo(db *sql.DB) error {
	_, err := db.Exec(`
CREATE TABLE IF NOT EXISTS video_files (
	id         INTEGER PRIMARY KEY,
	game       TEXT NOT NULL,
	session_id INTEGER REFERENCES sessions(id) ON DELETE SET NULL,
	path       TEXT NOT NULL DEFAULT '',
	owned      INTEGER NOT NULL DEFAULT 0,
	zero_at    INTEGER NOT NULL DEFAULT 0,
	ended_at   INTEGER NOT NULL DEFAULT 0,
	status     TEXT NOT NULL DEFAULT 'recording',
	kind       TEXT NOT NULL DEFAULT 'rec',
	bytes      INTEGER NOT NULL DEFAULT 0,
	source_id  INTEGER NOT NULL DEFAULT 0,
	delay_ms   INTEGER NOT NULL DEFAULT 0,
	format     TEXT NOT NULL DEFAULT '',
	obs        TEXT NOT NULL DEFAULT '',
	mode       TEXT NOT NULL DEFAULT '',
	scene      TEXT NOT NULL DEFAULT '',
	sync       TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS video_laps (
	lap_id   INTEGER NOT NULL REFERENCES laps(id) ON DELETE CASCADE,
	file_id  INTEGER NOT NULL REFERENCES video_files(id) ON DELETE CASCADE,
	start_ms INTEGER NOT NULL,
	lap_ms   INTEGER NOT NULL,
	starred  INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (lap_id, file_id)
);
CREATE INDEX IF NOT EXISTS video_laps_file ON video_laps(file_id);
CREATE INDEX IF NOT EXISTS video_files_session ON video_files(session_id);`)
	if err != nil {
		return err
	}
	// libraries from the first test builds lack these, and sync came with 1.0.22 (D-306)
	for _, c := range []string{"mode", "scene", "sync"} {
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('video_files') WHERE name = ?`, c).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			if _, err := db.Exec(`ALTER TABLE video_files ADD COLUMN ` + c + ` TEXT NOT NULL DEFAULT ''`); err != nil {
				return err
			}
		}
	}
	return nil
}

const videoFileCols = `id, game, COALESCE(session_id, 0), path, owned, zero_at, ended_at, status, kind, bytes, source_id, delay_ms, format, obs, mode, scene, sync`

func scanVideoFile(sc interface{ Scan(...any) error }) (VideoFile, error) {
	var f VideoFile
	var zero, ended int64
	err := sc.Scan(&f.ID, &f.Game, &f.SessionID, &f.Path, &f.Owned, &zero, &ended, &f.Status, &f.Kind, &f.Bytes, &f.SourceID, &f.Delay, &f.Format, &f.OBS, &f.Mode, &f.Scene, &f.Sync)
	f.Zero, f.EndedAt = fromMS(zero), fromMS(ended)
	return f, err
}

// InsertVideoFile adds a recording; f.ID is set.
func (q Q) InsertVideoFile(f *VideoFile) error {
	if f.Status == "" {
		f.Status = VideoRecording
	}
	if f.Kind == "" {
		f.Kind = "rec"
	}
	res, err := q.ex.Exec(`INSERT INTO video_files (game, session_id, path, owned, zero_at, ended_at, status, kind, bytes, source_id, delay_ms, format, obs, mode, scene, sync)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, f.Game, nullID(f.SessionID), f.Path, f.Owned, msOrZero(f.Zero), msOrZero(f.EndedAt),
		f.Status, f.Kind, f.Bytes, f.SourceID, f.Delay, f.Format, f.OBS, f.Mode, f.Scene, f.Sync)
	if err != nil {
		return err
	}
	f.ID, err = res.LastInsertId()
	return err
}

func msOrZero(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

// VideoFile returns one video file.
func (q Q) VideoFile(id int64) (VideoFile, error) {
	return scanVideoFile(q.ex.QueryRow(`SELECT `+videoFileCols+` FROM video_files WHERE id = ?`, id))
}

// VideoFilesByStatus lists the video files with a status, oldest first.
func (q Q) VideoFilesByStatus(status string) ([]VideoFile, error) {
	rows, err := q.ex.Query(`SELECT `+videoFileCols+` FROM video_files WHERE status = ? ORDER BY id`, status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []VideoFile
	for rows.Next() {
		f, err := scanVideoFile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// FinishVideoFile records where a recording ended up and that it is finished.
func (q Q) FinishVideoFile(id int64, path string, ended time.Time, status string, bytes int64) error {
	_, err := q.ex.Exec(`UPDATE video_files SET path = CASE WHEN ? <> '' THEN ? ELSE path END, ended_at = ?, status = ?, bytes = ? WHERE id = ?`,
		path, path, msOrZero(ended), status, bytes, id)
	return err
}

// SetVideoPath records the file a recording writes to (known once OBS has opened it).
func (q Q) SetVideoPath(id int64, path string) error {
	_, err := q.ex.Exec(`UPDATE video_files SET path = ? WHERE id = ?`, path, id)
	return err
}

// SetVideoZero corrects the wall-clock time of a recording's first frame (and of its laps' places).
func (q Q) SetVideoZero(id int64, zero time.Time) error {
	_, err := q.ex.Exec(`UPDATE video_files SET zero_at = ? WHERE id = ?`, msOrZero(zero), id)
	return err
}

// SetVideoDelay stores a file's sync correction (ms, + = the picture comes later) and how it was found (VideoFile.Sync).
func (q Q) SetVideoDelay(id int64, ms int, how string) error {
	_, err := q.ex.Exec(`UPDATE video_files SET delay_ms = ?, sync = ? WHERE id = ?`, ms, how, id)
	return err
}

// InsertVideoLap places a lap in a video file (again: the place is replaced).
func (q Q) InsertVideoLap(v VideoLap) error {
	_, err := q.ex.Exec(`INSERT INTO video_laps (lap_id, file_id, start_ms, lap_ms, starred) VALUES (?,?,?,?,?)
		ON CONFLICT (lap_id, file_id) DO UPDATE SET start_ms = excluded.start_ms, lap_ms = excluded.lap_ms`,
		v.LapID, v.FileID, v.StartMs, v.LapMs, v.Starred)
	return err
}

// VideoOfLap is a lap's place in a video file that is on disk, with the file.
type VideoOfLap struct {
	VideoLap
	File VideoFile `json:"file"`
}

// VideosOfLaps returns, per lap, the video file that holds it (a clip before the whole recording;
// files that are gone are left out).
func (q Q) VideosOfLaps(lapIDs []int64) (map[int64]VideoOfLap, error) {
	out := map[int64]VideoOfLap{}
	if len(lapIDs) == 0 {
		return out, nil
	}
	args := make([]any, len(lapIDs))
	for i, id := range lapIDs {
		args[i] = id
	}
	rows, err := q.ex.Query(`SELECT v.lap_id, v.file_id, v.start_ms, v.lap_ms, v.starred, f.id, f.game, COALESCE(f.session_id, 0), f.path, f.owned, f.zero_at, f.ended_at, f.status, f.kind, f.bytes, f.source_id, f.delay_ms, f.format, f.obs, f.mode, f.scene, f.sync
		FROM video_laps v JOIN video_files f ON f.id = v.file_id
		WHERE f.status IN ('done', 'recording') AND v.lap_id IN (?`+strings.Repeat(",?", len(lapIDs)-1)+`)
		ORDER BY f.kind = 'clip' DESC, f.id DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var v VideoOfLap
		var zero, ended int64
		f := &v.File
		if err := rows.Scan(&v.LapID, &v.FileID, &v.StartMs, &v.LapMs, &v.Starred,
			&f.ID, &f.Game, &f.SessionID, &f.Path, &f.Owned, &zero, &ended, &f.Status, &f.Kind, &f.Bytes, &f.SourceID, &f.Delay, &f.Format, &f.OBS, &f.Mode, &f.Scene, &f.Sync); err != nil {
			return nil, err
		}
		f.Zero, f.EndedAt = fromMS(zero), fromMS(ended)
		if _, ok := out[v.LapID]; !ok {
			out[v.LapID] = v
		}
	}
	return out, rows.Err()
}

// StarVideoLap marks a lap's video as kept for good (or not).
func (q Q) StarVideoLap(lapID int64, on bool) error {
	_, err := q.ex.Exec(`UPDATE video_laps SET starred = ? WHERE lap_id = ?`, on, lapID)
	return err
}

// VideoLapsOfFile lists the laps placed in one file, in order.
func (q Q) VideoLapsOfFile(fileID int64) ([]VideoLap, error) {
	rows, err := q.ex.Query(`SELECT lap_id, file_id, start_ms, lap_ms, starred FROM video_laps WHERE file_id = ? ORDER BY start_ms`, fileID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []VideoLap
	for rows.Next() {
		var v VideoLap
		if err := rows.Scan(&v.LapID, &v.FileID, &v.StartMs, &v.LapMs, &v.Starred); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// VideoKeepLap is a lap with video and what the keep rules need to know about it.
type VideoKeepLap struct {
	VideoLap
	Valid     bool
	Pit       bool
	At        time.Time
	SessionID int64
	Kind      string // session kind: practice, qualifying, race, …
	Game      string
	Car       string
	Track     string
	Delay     int // the file's own sync correction (ms)
}

// VideoKeepLaps lists every lap of the user's own placed in a video file that is on disk (laps from data
// packs never count for the keep rules: they are not the user's, CLAUDE.md ext rule).
func (q Q) VideoKeepLaps() ([]VideoKeepLap, error) {
	rows, err := q.ex.Query(`SELECT v.lap_id, v.file_id, v.start_ms, v.lap_ms, v.starred, l.valid, l.pit, l.at, l.session_id, s.kind, s.game, s.car, s.track, f.delay_ms
		FROM video_laps v JOIN video_files f ON f.id = v.file_id JOIN laps l ON l.id = v.lap_id JOIN sessions s ON s.id = l.session_id
		WHERE f.status = 'done' AND s.ext = '' AND f.kind <> 'pack' ORDER BY l.at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []VideoKeepLap
	for rows.Next() {
		var k VideoKeepLap
		var at int64
		if err := rows.Scan(&k.LapID, &k.FileID, &k.StartMs, &k.LapMs, &k.Starred, &k.Valid, &k.Pit, &at, &k.SessionID, &k.Kind, &k.Game, &k.Car, &k.Track, &k.Delay); err != nil {
			return nil, err
		}
		k.At = fromMS(at)
		out = append(out, k)
	}
	return out, rows.Err()
}

// SetVideoStatus changes a file's status and size (e.g. deleted by the disk limit, or missing).
func (q Q) SetVideoStatus(id int64, status string, bytes int64) error {
	_, err := q.ex.Exec(`UPDATE video_files SET status = ?, bytes = ? WHERE id = ?`, status, bytes, id)
	return err
}

// ForgetPackVideos removes the rows of the lap videos a removed data pack brought (their folder is gone).
func (q Q) ForgetPackVideos(dir string) error {
	prefix := strings.TrimRight(dir, `\/`) + string(filepath.Separator)
	_, err := q.ex.Exec(`DELETE FROM video_files WHERE kind = 'pack' AND instr(path, ?) = 1`, prefix) // instr: also with non-ASCII folder names
	return err
}
