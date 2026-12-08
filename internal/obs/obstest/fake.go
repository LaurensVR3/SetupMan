// Package obstest is a stand-in OBS for tests: a WebSocket server that speaks enough of
// obs-websocket 5 for SetupMan's lap video (spec D-287). It never records anything; it writes an
// empty file where OBS would have written the recording.
package obstest

import (
	"bufio"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Server is a fake OBS.
type Server struct {
	Password  string
	OBS       string // reported OBS version, default "31.0.0"
	Format    string // recording format, default "hybrid_mp4"
	Streaming bool
	// Template, when set, is copied to every new recording (a real video for checks in the browser).
	Template string
	// SourceRecord: the Source Record plugin is installed (game-only recording).
	SourceRecord bool
	Scene        string              // the scene shown now (default "Stream")
	SceneList    []string            // every scene (default Stream, Game only)
	InputList    []string            // sources (default Game Capture, Webcam)
	SceneItems   map[string][]string // scene → sources added to it over obs-websocket
	Color        string              // Settings → Advanced → Video → Color Format ("" = NV12)
	Filters      map[string]string   // "source/filter" → kind
	FilterSet    map[string]map[string]any
	SourceFiles  []string // Source Record recordings written
	// SourceW × SourceH: the picture size of every source (default 2560 × 1080; every source is in the
	// scene "Stream"). As real OBS with NVENC H.264, Source Record answers "started" but writes no file
	// when the picture it records is wider or taller than 4096 px.
	SourceW, SourceH int
	SourceFail       bool // Source Record answers "started" but writes no file (any other encoder problem)
	// StartDelay: StartRecord answers at once and the recording runs this much later (as real OBS,
	// which starts it on its own thread). FailStart: StartRecord answers but nothing records (full disk).
	// Lag: the running time OBS reports is this much behind (real OBS: about a second until the first frames
	// are written, rig 2026-12-08); never below 0.
	Lag        time.Duration
	StartDelay time.Duration
	FailStart  bool
	// RecEncoder: the encoder OBS records with (Simple mode name, default "nvenc"). As real NVENC H.264, Source
	// Record's H.264 encoders write nothing for a source wider or taller than 4096 px, also when scaled down
	// (rig 2026-12-08); its HEVC encoders take up to 8192 px.
	RecEncoder string
	InputSet   map[string]map[string]any // settings of the sources SetupMan made or changed
	// NoAppAudio: OBS has no Application Audio Capture (before OBS 28), so SetupMan can't add the game's own sound.
	NoAppAudio bool
	srcRec     string // file Source Record writes now

	ln        net.Listener
	mu        sync.Mutex
	conns     []net.Conn
	listeners []*conn
	rec       bool
	started   time.Time
	dir       string
	file      string
	// Log lists every request in the order it arrived; Chapters every chapter name.
	Log      []string
	Chapters []string
	Files    []string // recordings written (paths)
}

// Start listens on a free local port.
func Start(dir string) (*Server, error) { return StartOn("127.0.0.1:0", dir) }

// StartOn listens on the given address.
func StartOn(addr, dir string) (*Server, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	s := &Server{ln: ln, dir: dir, OBS: "31.0.0", Format: "hybrid_mp4"}
	go s.accept()
	return s, nil
}

// Addr is the address to connect to.
func (s *Server) Addr() string { return s.ln.Addr().String() }

// Close stops the server and ends every connection.
func (s *Server) Close() {
	s.ln.Close()
	s.mu.Lock()
	for _, c := range s.conns {
		c.Close()
	}
	s.mu.Unlock()
}

// Drop ends every connection but keeps listening and recording (a network blip).
func (s *Server) Drop() {
	s.mu.Lock()
	for _, c := range s.conns {
		c.Close()
	}
	s.conns = nil
	s.mu.Unlock()
}

// Recording reports whether the fake records.
func (s *Server) Recording() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.rec
}

// Requests returns a copy of the request log.
func (s *Server) Requests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.Log...)
}

// StartByUser starts a recording as if the user pressed Start Recording in OBS.
func (s *Server) StartByUser() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.startLocked()
}

func (s *Server) accept() {
	for {
		c, err := s.ln.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		s.conns = append(s.conns, c)
		s.mu.Unlock()
		go s.serve(c)
	}
}

type conn struct {
	c   net.Conn
	br  *bufio.Reader
	wmu sync.Mutex
}

func (k *conn) write(op int, d any) {
	b, _ := json.Marshal(map[string]any{"op": op, "d": d})
	k.wmu.Lock()
	defer k.wmu.Unlock()
	hdr := []byte{0x81}
	switch n := len(b); {
	case n < 126:
		hdr = append(hdr, byte(n))
	case n <= 0xFFFF:
		hdr = append(hdr, 126, byte(n>>8), byte(n))
	default:
		hdr = append(hdr, 127)
		hdr = binary.BigEndian.AppendUint64(hdr, uint64(n))
	}
	k.c.Write(append(hdr, b...))
}

func (k *conn) read() ([]byte, error) {
	var h [2]byte
	if _, err := io.ReadFull(k.br, h[:]); err != nil {
		return nil, err
	}
	n := uint64(h[1] & 0x7F)
	switch n {
	case 126:
		var b [2]byte
		io.ReadFull(k.br, b[:])
		n = uint64(binary.BigEndian.Uint16(b[:]))
	case 127:
		var b [8]byte
		io.ReadFull(k.br, b[:])
		n = binary.BigEndian.Uint64(b[:])
	}
	var m [4]byte
	if h[1]&0x80 != 0 {
		io.ReadFull(k.br, m[:])
	}
	p := make([]byte, n)
	if _, err := io.ReadFull(k.br, p); err != nil {
		return nil, err
	}
	for i := range p {
		p[i] ^= m[i&3]
	}
	if h[0]&0x0F == 0x8 {
		return nil, io.EOF
	}
	return p, nil
}

func (s *Server) serve(c net.Conn) {
	defer c.Close()
	br := bufio.NewReader(c)
	req, err := http.ReadRequest(br)
	if err != nil {
		return
	}
	h := sha1.Sum([]byte(req.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	io.WriteString(c, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: "+
		base64.StdEncoding.EncodeToString(h[:])+"\r\nSec-WebSocket-Protocol: obswebsocket.json\r\n\r\n")
	k := &conn{c: c, br: br}
	hello := map[string]any{"obsWebSocketVersion": "5.5.4", "rpcVersion": 1}
	const salt, challenge = "c2FsdA==", "Y2hhbGxlbmdl"
	if s.Password != "" {
		hello["authentication"] = map[string]any{"salt": salt, "challenge": challenge}
	}
	k.write(0, hello)
	b, err := k.read()
	if err != nil {
		return
	}
	var m struct {
		Op int `json:"op"`
		D  struct {
			Auth string `json:"authentication"`
		} `json:"d"`
	}
	if json.Unmarshal(b, &m) != nil || m.Op != 1 {
		return
	}
	if s.Password != "" {
		a := sha256.Sum256([]byte(s.Password + salt))
		sec := base64.StdEncoding.EncodeToString(a[:])
		a = sha256.Sum256([]byte(sec + challenge))
		if m.D.Auth != base64.StdEncoding.EncodeToString(a[:]) {
			k.wmu.Lock()
			c.Write([]byte{0x88, 2, 0x0F, 0xA9}) // close 4009
			k.wmu.Unlock()
			return
		}
	}
	k.write(2, map[string]any{"negotiatedRpcVersion": 1})
	s.mu.Lock()
	s.listeners = append(s.listeners, k)
	s.mu.Unlock()
	for {
		b, err := k.read()
		if err != nil {
			return
		}
		var r struct {
			Op int `json:"op"`
			D  struct {
				Type string          `json:"requestType"`
				ID   string          `json:"requestId"`
				Data json.RawMessage `json:"requestData"`
			} `json:"d"`
		}
		if json.Unmarshal(b, &r) != nil || r.Op != 6 {
			continue
		}
		data, code, comment := s.handle(r.D.Type, r.D.Data)
		resp := map[string]any{"requestType": r.D.Type, "requestId": r.D.ID,
			"requestStatus": map[string]any{"result": code == 100, "code": code, "comment": comment}}
		if data != nil {
			resp["responseData"] = data
		}
		k.write(7, resp)
	}
}

func (s *Server) event(typ string, data any) {
	for _, k := range s.listeners {
		k.write(5, map[string]any{"eventType": typ, "eventIntent": 64, "eventData": data})
	}
}

func (s *Server) startLocked() {
	s.rec, s.started = true, time.Now()
	s.file = filepath.Join(s.dir, time.Now().Format("2006-01-02 15-04-05.000")+".mp4")
	var data []byte
	if s.Template != "" {
		data, _ = os.ReadFile(s.Template)
	}
	_ = os.WriteFile(s.file, data, 0o644)
	s.Files = append(s.Files, s.file)
	s.event("RecordStateChanged", map[string]any{"outputActive": true, "outputState": "OBS_WEBSOCKET_OUTPUT_STARTED", "outputPath": nil})
}

func (s *Server) handle(typ string, raw json.RawMessage) (any, int, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Log = append(s.Log, typ)
	var in map[string]any
	_ = json.Unmarshal(raw, &in)
	switch typ {
	case "GetVersion":
		return map[string]any{"obsVersion": s.OBS, "obsWebSocketVersion": "5.5.4", "rpcVersion": 1, "platform": "windows",
			"availableRequests": []string{"GetVersion", "GetRecordStatus", "StartRecord", "StopRecord", "CreateRecordChapter",
				"GetRecordDirectory", "SetRecordDirectory", "GetProfileParameter", "SetProfileParameter", "GetStreamStatus",
				"GetSceneList", "SetCurrentProgramScene", "GetInputList", "GetInputKindList", "CreateInput", "SetInputSettings", "GetSceneItemList", "RemoveSceneItem", "RemoveSourceFilter", "GetSourceFilterKindList", "GetSourceFilter", "CreateSourceFilter",
				"SetSourceFilterSettings", "CallVendorRequest"}}, 100, ""
	case "GetRecordStatus":
		var d int64
		if s.rec {
			d = max(0, (time.Since(s.started) - s.Lag).Milliseconds())
		}
		return map[string]any{"outputActive": s.rec, "outputPaused": false, "outputDuration": d, "outputBytes": d * 1000, "outputTimecode": ""}, 100, ""
	case "GetStreamStatus":
		return map[string]any{"outputActive": s.Streaming}, 100, ""
	case "StartRecord":
		if s.rec {
			return nil, 500, "recording already active"
		}
		switch {
		case s.FailStart:
		case s.StartDelay > 0:
			time.AfterFunc(s.StartDelay, func() {
				s.mu.Lock()
				defer s.mu.Unlock()
				if !s.rec {
					s.startLocked()
				}
			})
		default:
			s.startLocked()
		}
		return nil, 100, ""
	case "StopRecord":
		if !s.rec {
			return nil, 501, "recording not active"
		}
		s.rec = false
		s.event("RecordStateChanged", map[string]any{"outputActive": false, "outputState": "OBS_WEBSOCKET_OUTPUT_STOPPED", "outputPath": s.file})
		return map[string]any{"outputPath": s.file}, 100, ""
	case "CreateRecordChapter":
		name, _ := in["chapterName"].(string)
		s.Chapters = append(s.Chapters, name)
		return nil, 100, ""
	case "GetRecordDirectory":
		return map[string]any{"recordDirectory": s.dir}, 100, ""
	case "SetRecordDirectory":
		if d, _ := in["recordDirectory"].(string); d != "" {
			s.dir = d
		}
		return nil, 100, ""
	case "GetProfileParameter":
		name, _ := in["parameterName"].(string)
		cat, _ := in["parameterCategory"].(string)
		switch {
		case cat == "Output" && name == "Mode":
			return map[string]any{"parameterValue": "Simple", "defaultParameterValue": "Simple"}, 100, ""
		case cat == "Video" && name == "ColorFormat":
			c := s.Color
			if c == "" {
				c = "NV12"
			}
			return map[string]any{"parameterValue": c, "defaultParameterValue": "NV12"}, 100, ""
		case cat == "SimpleOutput" && name == "RecEncoder":
			e := s.RecEncoder
			if e == "" {
				e = "nvenc"
			}
			return map[string]any{"parameterValue": e, "defaultParameterValue": "x264"}, 100, ""
		case cat == "SimpleOutput" && name == "RecFormat2":
			return map[string]any{"parameterValue": s.Format, "defaultParameterValue": "hybrid_mp4"}, 100, ""
		}
		return map[string]any{"parameterValue": nil}, 100, ""
	case "GetSceneList":
		if s.Scene == "" {
			s.Scene = "Stream"
		}
		if s.SceneList == nil {
			s.SceneList = []string{"Stream", "Game only"}
		}
		var list []map[string]any
		for i := len(s.SceneList) - 1; i >= 0; i-- {
			list = append(list, map[string]any{"sceneName": s.SceneList[i], "sceneIndex": i})
		}
		return map[string]any{"currentProgramSceneName": s.Scene, "scenes": list}, 100, ""
	case "SetCurrentProgramScene":
		s.Scene, _ = in["sceneName"].(string)
		return nil, 100, ""
	case "CreateScene":
		name, _ := in["sceneName"].(string)
		if s.SceneList == nil {
			s.SceneList = []string{"Stream", "Game only"}
		}
		for _, x := range s.SceneList {
			if x == name {
				return nil, 601, "a scene with that name already exists" // ResourceAlreadyExists
			}
		}
		s.SceneList = append(s.SceneList, name)
		return map[string]any{"sceneUuid": "fake"}, 100, ""
	case "CreateSceneItem":
		scene, _ := in["sceneName"].(string)
		src, _ := in["sourceName"].(string)
		if s.SceneItems == nil {
			s.SceneItems = map[string][]string{}
		}
		s.SceneItems[scene] = append(s.SceneItems[scene], src)
		return map[string]any{"sceneItemId": len(s.SceneItems[scene])}, 100, ""
	case "CreateInput":
		scene, _ := in["sceneName"].(string)
		name, _ := in["inputName"].(string)
		for _, x := range s.InputList {
			if x == name {
				return nil, 601, "a source with that name already exists"
			}
		}
		if s.InputList == nil {
			s.InputList = []string{"Game Capture", "Webcam"}
		}
		s.InputList = append(s.InputList, name)
		if s.InputSet == nil {
			s.InputSet = map[string]map[string]any{}
		}
		set, _ := in["inputSettings"].(map[string]any)
		s.InputSet[name] = set
		if s.SceneItems == nil {
			s.SceneItems = map[string][]string{}
		}
		s.SceneItems[scene] = append(s.SceneItems[scene], name)
		return map[string]any{"sceneItemId": len(s.SceneItems[scene])}, 100, ""
	case "GetInputKindList":
		kinds := []string{"window_capture", "game_capture", "monitor_capture", "wasapi_input_capture", "wasapi_output_capture"}
		if !s.NoAppAudio {
			kinds = append(kinds, "wasapi_process_output_capture")
		}
		return map[string]any{"inputKinds": kinds}, 100, ""
	case "SetInputSettings":
		name, _ := in["inputName"].(string)
		if !s.hasInput(name) {
			return nil, 600, "no such source"
		}
		if s.InputSet == nil {
			s.InputSet = map[string]map[string]any{}
		}
		if s.InputSet[name] == nil {
			s.InputSet[name] = map[string]any{}
		}
		set, _ := in["inputSettings"].(map[string]any)
		for k, v := range set {
			s.InputSet[name][k] = v
		}
		return nil, 100, ""
	case "GetSceneItemList":
		scene, _ := in["sceneName"].(string)
		var items []map[string]any
		for i, x := range s.SceneItems[scene] {
			if x != "" {
				items = append(items, map[string]any{"sceneItemId": i + 1, "sourceName": x})
			}
		}
		return map[string]any{"sceneItems": items}, 100, ""
	case "RemoveSceneItem":
		scene, _ := in["sceneName"].(string)
		if i := toInt(in["sceneItemId"]) - 1; i >= 0 && i < len(s.SceneItems[scene]) {
			s.SceneItems[scene][i] = "" // ids stay as they are
			return nil, 100, ""
		}
		return nil, 600, "no such scene item"
	case "RemoveSourceFilter":
		key := fmt.Sprint(in["sourceName"], "/", in["filterName"])
		if _, ok := s.Filters[key]; !ok {
			return nil, 600, "no filter"
		}
		delete(s.Filters, key)
		delete(s.FilterSet, key)
		return nil, 100, ""
	case "GetVideoSettings":
		return map[string]any{"baseWidth": 2560, "baseHeight": 1080, "outputWidth": 2560, "outputHeight": 1080, "fpsNumerator": 60, "fpsDenominator": 1}, 100, ""
	case "SetSceneItemTransform":
		return nil, 100, ""
	case "GetSceneItemId":
		scene, _ := in["sceneName"].(string)
		src, _ := in["sourceName"].(string)
		if scene == "Stream" {
			return map[string]any{"sceneItemId": 1}, 100, ""
		}
		for i, x := range s.SceneItems[scene] {
			if x == src {
				return map[string]any{"sceneItemId": i + 1}, 100, ""
			}
		}
		return nil, 600, "no such scene item"
	case "GetSceneItemTransform":
		w, h := s.sourceSize()
		return map[string]any{"sceneItemTransform": map[string]any{"sourceWidth": float64(w), "sourceHeight": float64(h)}}, 100, ""
	case "GetInputList":
		if s.InputList == nil {
			s.InputList = []string{"Game Capture", "Webcam"}
		}
		var list []map[string]any
		for _, n := range s.InputList {
			list = append(list, map[string]any{"inputName": n, "inputKind": "game_capture"})
		}
		return map[string]any{"inputs": list}, 100, ""
	case "GetSourceFilterKindList":
		kinds := []string{"color_filter", "crop_filter"}
		if s.SourceRecord {
			kinds = append(kinds, "source_record_filter")
		}
		return map[string]any{"sourceFilterKinds": kinds}, 100, ""
	case "GetSourceFilter":
		key := fmt.Sprint(in["sourceName"], "/", in["filterName"])
		if _, ok := s.Filters[key]; !ok {
			return nil, 600, "no filter"
		}
		return map[string]any{"filterKind": s.Filters[key], "filterSettings": s.FilterSet[key]}, 100, ""
	case "CreateSourceFilter":
		key := fmt.Sprint(in["sourceName"], "/", in["filterName"])
		kind, _ := in["filterKind"].(string)
		if kind == "source_record_filter" && !s.SourceRecord {
			return nil, 605, "unknown filter kind"
		}
		if s.Filters == nil {
			s.Filters, s.FilterSet = map[string]string{}, map[string]map[string]any{}
		}
		if _, ok := s.Filters[key]; ok {
			return nil, 601, "exists"
		}
		s.Filters[key] = kind
		set, _ := in["filterSettings"].(map[string]any)
		s.FilterSet[key] = set
		return nil, 100, ""
	case "SetSourceFilterSettings":
		key := fmt.Sprint(in["sourceName"], "/", in["filterName"])
		if _, ok := s.Filters[key]; !ok {
			return nil, 600, "no filter"
		}
		set, _ := in["filterSettings"].(map[string]any)
		if overlay, _ := in["overlay"].(bool); !overlay {
			s.FilterSet[key] = map[string]any{}
		}
		for k, v := range set {
			s.FilterSet[key][k] = v
		}
		return nil, 100, ""
	case "CallVendorRequest":
		if in["vendorName"] != "source-record" || !s.SourceRecord {
			return nil, 604, "no such vendor"
		}
		d, _ := in["requestData"].(map[string]any)
		key := fmt.Sprint(d["source"], "/", d["filter"])
		set := s.FilterSet[key]
		switch in["requestType"] {
		case "record_start":
			if set == nil {
				return map[string]any{"vendorName": "source-record", "requestType": "record_start", "responseData": map[string]any{"error": "filter not found", "success": false}}, 100, ""
			}
			w, h := s.sourceSize() // scaling down does not help H.264 (rig 2026-12-08)
			enc, _ := set["encoder"].(string)
			maxSide := 4096
			if strings.Contains(enc, "hevc") || strings.Contains(enc, "av1") {
				maxSide = 8192
			}
			if on, _ := set["scale"].(bool); on && !strings.Contains(enc, "nvenc") {
				w, h = toInt(set["width"]), toInt(set["height"])
			}
			if w > maxSide || h > maxSide || s.SourceFail { // the encoder refuses the size: "success", but nothing records
				break
			}
			dir, _ := set["path"].(string)
			s.srcRec = filepath.Join(dir, "SetupMan "+time.Now().Format("2006-01-02 15-04-05")+".mp4")
			var data []byte
			if s.Template != "" {
				data, _ = os.ReadFile(s.Template)
			}
			_ = os.WriteFile(s.srcRec, data, 0o644)
			s.SourceFiles = append(s.SourceFiles, s.srcRec)
		case "record_stop":
			s.srcRec = ""
		case "record_add_chapter":
			name, _ := d["chapter_name"].(string)
			s.Chapters = append(s.Chapters, "source:"+name)
		}
		return map[string]any{"vendorName": "source-record", "requestType": in["requestType"], "responseData": map[string]any{"success": true}}, 100, ""
	case "SetProfileParameter":
		if in["parameterName"] == "RecFormat2" {
			s.Format, _ = in["parameterValue"].(string)
		}
		return nil, 100, ""
	}
	return nil, 204, "unknown request"
}

func (s *Server) sourceSize() (int, int) {
	if s.SourceW == 0 {
		return 2560, 1080
	}
	return s.SourceW, s.SourceH
}

// toInt reads a JSON number (or an int put there by the fake itself).
func toInt(x any) int {
	switch n := x.(type) {
	case float64:
		return int(n)
	case int:
		return n
	}
	return 0
}

// SetStreaming starts or stops the (pretend) stream, with the event OBS sends.
func (s *Server) SetStreaming(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Streaming = on
	s.event("StreamStateChanged", map[string]any{"outputActive": on, "outputState": "OBS_WEBSOCKET_OUTPUT_STARTED"})
}

// CurrentScene is the scene shown now.
func (s *Server) CurrentScene() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Scene
}

// ItemsOf lists the sources SetupMan added to a scene.
func (s *Server) ItemsOf(scene string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.SceneItems[scene]...)
}

// SourceRecording is the file Source Record writes now ("" = none).
func (s *Server) SourceRecording() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.srcRec
}

// StartedAt is when the recording started (the first frame).
func (s *Server) StartedAt() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.started
}

// SetLag changes how far the reported running time is behind.
func (s *Server) SetLag(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Lag = d
}

// hasInput: a source of that name is there (the default sources, or one made over obs-websocket). Called with s.mu held.
func (s *Server) hasInput(name string) bool {
	if s.InputList == nil {
		s.InputList = []string{"Game Capture", "Webcam"}
	}
	for _, x := range s.InputList {
		if x == name {
			return true
		}
	}
	return false
}

// Split starts a new file as OBS's Split Recording does: the running time goes on counting from the
// first file's start, and OBS sends RecordFileChanged with the new file.
func (s *Server) Split() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.file = filepath.Join(s.dir, time.Now().Format("2006-01-02 15-04-05.000")+" split.mp4")
	_ = os.WriteFile(s.file, nil, 0o644)
	s.Files = append(s.Files, s.file)
	s.event("RecordFileChanged", map[string]any{"newOutputPath": s.file})
	return s.file
}
