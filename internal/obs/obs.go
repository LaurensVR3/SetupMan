// Package obs talks to OBS Studio over its built-in WebSocket server (obs-websocket 5, part of OBS
// since version 28; spec D-287). SetupMan uses it to start and stop recordings, to ask how far a
// recording is (the video time of each lap line crossing) and to put lap chapters in the file.
package obs

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// DefaultAddress is obs-websocket's own default.
const DefaultAddress = "localhost:4455"

// Protocol op codes (obs-websocket 5).
const (
	opHello      = 0
	opIdentify   = 1
	opIdentified = 2
	opEvent      = 5
	opRequest    = 6
	opResponse   = 7
)

// Event subscriptions: General (ExitStarted) and Outputs (recording state, new files).
const subscribe = 1<<0 | 1<<6

// Close codes OBS uses that SetupMan explains to the user.
const (
	CloseAuthFailed     = 4009
	CloseUnsupportedRPC = 4010
)

// Errors with a plain explanation for the user.
var (
	ErrPassword = errors.New("OBS refused the password: check the password in Settings → Telemetry → Video (OBS: Tools → WebSocket Server Settings)")
	ErrNoServer = errors.New("OBS is not reachable: start OBS and switch on its WebSocket server (Tools → WebSocket Server Settings)")
	ErrClosed   = errors.New("the connection to OBS ended")
)

// Event is something OBS reports by itself.
type Event struct {
	Type string          `json:"eventType"`
	Data json.RawMessage `json:"eventData"`
}

// RequestError is a request OBS turned down.
type RequestError struct {
	Request string
	Code    int
	Comment string
}

func (e *RequestError) Error() string {
	if e.Comment != "" {
		return fmt.Sprintf("OBS: %s failed: %s (%d)", e.Request, e.Comment, e.Code)
	}
	return fmt.Sprintf("OBS: %s failed (%d)", e.Request, e.Code)
}

// Client is one connection to OBS.
type Client struct {
	ws      *wsConn
	mu      sync.Mutex
	pending map[string]chan response
	next    int
	events  chan Event
	done    chan struct{}
	err     error
	closing bool
	// from the Hello message
	WebSocketVersion string
	RPCVersion       int
}

type response struct {
	Type   string `json:"requestType"`
	ID     string `json:"requestId"`
	Status struct {
		Result  bool   `json:"result"`
		Code    int    `json:"code"`
		Comment string `json:"comment"`
	} `json:"requestStatus"`
	Data json.RawMessage `json:"responseData"`
}

type message struct {
	Op int             `json:"op"`
	D  json.RawMessage `json:"d"`
}

// authString is obs-websocket's answer to its challenge: base64(sha256(base64(sha256(password + salt)) + challenge)).
func authString(password, salt, challenge string) string {
	s := sha256.Sum256([]byte(password + salt))
	secret := base64.StdEncoding.EncodeToString(s[:])
	a := sha256.Sum256([]byte(secret + challenge))
	return base64.StdEncoding.EncodeToString(a[:])
}

// Dial connects to OBS at addr ("host:port") and identifies, with the password when OBS asks for one.
func Dial(ctx context.Context, addr, password string) (*Client, error) {
	if addr == "" {
		addr = DefaultAddress
	}
	timeout := 5 * time.Second
	if dl, ok := ctx.Deadline(); ok {
		timeout = time.Until(dl)
	}
	ws, err := dialWS(addr, "obswebsocket.json", timeout)
	if err != nil {
		return nil, fmt.Errorf("%w (%v)", ErrNoServer, err)
	}
	fail := func(err error) (*Client, error) {
		ws.c.Close()
		var ce *CloseError
		if errors.As(err, &ce) && ce.Code == CloseAuthFailed {
			return nil, ErrPassword
		}
		if errors.As(err, &ce) && ce.Code == CloseUnsupportedRPC {
			return nil, errors.New("this OBS version can't be used: update OBS to version 28 or newer")
		}
		return nil, err
	}
	_ = ws.c.SetDeadline(time.Now().Add(timeout))
	b, err := ws.ReadMessage()
	if err != nil {
		return fail(err)
	}
	var m message
	var hello struct {
		Version string `json:"obsWebSocketVersion"`
		RPC     int    `json:"rpcVersion"`
		Auth    *struct {
			Challenge string `json:"challenge"`
			Salt      string `json:"salt"`
		} `json:"authentication"`
	}
	if json.Unmarshal(b, &m) != nil || m.Op != opHello || json.Unmarshal(m.D, &hello) != nil {
		return fail(errors.New("not an OBS WebSocket server (version 5, OBS 28 or newer)"))
	}
	id := map[string]any{"rpcVersion": 1, "eventSubscriptions": subscribe}
	if hello.Auth != nil {
		if password == "" {
			return fail(errors.New("OBS asks for a password: enter it in Settings → Telemetry → Video (OBS: Tools → WebSocket Server Settings)"))
		}
		id["authentication"] = authString(password, hello.Auth.Salt, hello.Auth.Challenge)
	}
	if err := send(ws, opIdentify, id); err != nil {
		return fail(err)
	}
	b, err = ws.ReadMessage()
	if err != nil {
		return fail(err)
	}
	if json.Unmarshal(b, &m) != nil || m.Op != opIdentified {
		return fail(errors.New("OBS did not accept SetupMan's connection"))
	}
	_ = ws.c.SetDeadline(time.Time{})
	c := &Client{ws: ws, pending: map[string]chan response{}, events: make(chan Event, 32), done: make(chan struct{}),
		WebSocketVersion: hello.Version, RPCVersion: hello.RPC}
	go c.read()
	return c, nil
}

func send(ws *wsConn, op int, d any) error {
	b, err := json.Marshal(map[string]any{"op": op, "d": d})
	if err != nil {
		return err
	}
	return ws.WriteText(b)
}

// read takes every message from OBS until the connection ends.
func (c *Client) read() {
	var err error
	defer func() {
		c.mu.Lock()
		if c.closing {
			err = nil
		} else if err == nil {
			err = ErrClosed
		}
		c.err = err
		for id, ch := range c.pending {
			close(ch)
			delete(c.pending, id)
		}
		c.mu.Unlock()
		close(c.done)
		close(c.events)
		c.ws.c.Close()
	}()
	for {
		var b []byte
		b, err = c.ws.ReadMessage()
		if err != nil {
			return
		}
		var m message
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		switch m.Op {
		case opResponse:
			var r response
			if json.Unmarshal(m.D, &r) != nil {
				continue
			}
			c.mu.Lock()
			ch := c.pending[r.ID]
			delete(c.pending, r.ID)
			c.mu.Unlock()
			if ch != nil {
				ch <- r
			}
		case opEvent:
			var e Event
			if json.Unmarshal(m.D, &e) != nil {
				continue
			}
			select {
			case c.events <- e:
			default: // nobody is listening fast enough: an event is dropped rather than blocking replies
			}
		}
	}
}

// Events delivers OBS's events; the channel closes when the connection ends.
func (c *Client) Events() <-chan Event { return c.events }

// Done is closed when the connection has ended.
func (c *Client) Done() <-chan struct{} { return c.done }

// Err is why the connection ended (nil while it is open or after Close).
func (c *Client) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// Close ends the connection.
func (c *Client) Close() {
	c.mu.Lock()
	c.closing = true
	c.mu.Unlock()
	_ = c.ws.Close()
	<-c.done
}

// Request sends one request and waits for its answer; out (may be nil) receives the response data.
func (c *Client) Request(ctx context.Context, typ string, data, out any) error {
	ch := make(chan response, 1)
	c.mu.Lock()
	if c.err != nil || c.isDone() {
		c.mu.Unlock()
		return ErrClosed
	}
	c.next++
	var r [4]byte
	_, _ = rand.Read(r[:])
	id := fmt.Sprintf("%d-%s", c.next, hex.EncodeToString(r[:]))
	c.pending[id] = ch
	c.mu.Unlock()
	d := map[string]any{"requestType": typ, "requestId": id}
	if data != nil {
		d["requestData"] = data
	}
	if err := send(c.ws, opRequest, d); err != nil {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return err
	}
	select {
	case resp, ok := <-ch:
		if !ok {
			return ErrClosed
		}
		if !resp.Status.Result {
			return &RequestError{Request: typ, Code: resp.Status.Code, Comment: resp.Status.Comment}
		}
		if out != nil && len(resp.Data) > 0 {
			return json.Unmarshal(resp.Data, out)
		}
		return nil
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return ctx.Err()
	}
}

func (c *Client) isDone() bool {
	select {
	case <-c.done:
		return true
	default:
		return false
	}
}

// Version is what GetVersion reports.
type Version struct {
	OBS       string   `json:"obsVersion"`
	WebSocket string   `json:"obsWebSocketVersion"`
	RPC       int      `json:"rpcVersion"`
	Requests  []string `json:"availableRequests"`
	Platform  string   `json:"platform"`
}

// Has reports whether OBS knows a request (newer requests: CreateRecordChapter needs OBS 30.2).
func (v Version) Has(req string) bool {
	for _, r := range v.Requests {
		if r == req {
			return true
		}
	}
	return false
}

// AtLeast reports whether the OBS version is at least major.minor.
func (v Version) AtLeast(major, minor int) bool {
	var a, b int
	if _, err := fmt.Sscanf(strings.TrimSpace(v.OBS), "%d.%d", &a, &b); err != nil {
		return false
	}
	return a > major || a == major && b >= minor
}

// Version asks OBS for its version and the requests it knows.
func (c *Client) Version(ctx context.Context) (Version, error) {
	var v Version
	err := c.Request(ctx, "GetVersion", nil, &v)
	return v, err
}

// RecordStatus is the state of OBS's recording.
type RecordStatus struct {
	Active     bool   `json:"outputActive"`
	Paused     bool   `json:"outputPaused"`
	Timecode   string `json:"outputTimecode"`
	DurationMs int64  `json:"outputDuration"`
	Bytes      int64  `json:"outputBytes"`
}

// RecordStatus asks how far the recording is.
func (c *Client) RecordStatus(ctx context.Context) (RecordStatus, error) {
	var s RecordStatus
	err := c.Request(ctx, "GetRecordStatus", nil, &s)
	return s, err
}

// StreamActive reports whether OBS is streaming.
func (c *Client) StreamActive(ctx context.Context) (bool, error) {
	var s struct {
		Active bool `json:"outputActive"`
	}
	err := c.Request(ctx, "GetStreamStatus", nil, &s)
	return s.Active, err
}

// StartRecord starts recording.
func (c *Client) StartRecord(ctx context.Context) error {
	return c.Request(ctx, "StartRecord", nil, nil)
}

// StopRecord stops recording and returns the file it wrote.
func (c *Client) StopRecord(ctx context.Context) (string, error) {
	var r struct {
		Path string `json:"outputPath"`
	}
	err := c.Request(ctx, "StopRecord", nil, &r)
	return r.Path, err
}

// RecordChapter adds a chapter marker (Hybrid MP4 recordings, OBS 30.2 and newer). OBS refuses a
// name of digits only, so callers name chapters like "Lap 3".
func (c *Client) RecordChapter(ctx context.Context, name string) error {
	return c.Request(ctx, "CreateRecordChapter", map[string]any{"chapterName": name}, nil)
}

// RecordDirectory is the folder OBS records into.
func (c *Client) RecordDirectory(ctx context.Context) (string, error) {
	var r struct {
		Dir string `json:"recordDirectory"`
	}
	err := c.Request(ctx, "GetRecordDirectory", nil, &r)
	return r.Dir, err
}

// SetRecordDirectory changes the folder OBS records into (obs-websocket 5.3, OBS 30 and newer).
func (c *Client) SetRecordDirectory(ctx context.Context, dir string) error {
	return c.Request(ctx, "SetRecordDirectory", map[string]any{"recordDirectory": dir}, nil)
}

// ProfileParameter reads one value of the current OBS profile (e.g. "Output", "Mode").
func (c *Client) ProfileParameter(ctx context.Context, category, name string) (string, error) {
	var r struct {
		Value *string `json:"parameterValue"`
	}
	if err := c.Request(ctx, "GetProfileParameter", map[string]any{"parameterCategory": category, "parameterName": name}, &r); err != nil {
		return "", err
	}
	if r.Value == nil {
		return "", nil
	}
	return *r.Value, nil
}

// SetProfileParameter changes one value of the current OBS profile.
func (c *Client) SetProfileParameter(ctx context.Context, category, name, value string) error {
	return c.Request(ctx, "SetProfileParameter", map[string]any{"parameterCategory": category, "parameterName": name, "parameterValue": value}, nil)
}

// RecordFormat is the container OBS records in: "hybrid_mp4", "mp4", "fragmented_mp4", "mkv", "mov",
// "flv", … ("" when it can't be read). Simple and advanced output mode keep it in different places.
func (c *Client) RecordFormat(ctx context.Context) (string, error) {
	mode, err := c.ProfileParameter(ctx, "Output", "Mode")
	if err != nil {
		return "", err
	}
	cat := "SimpleOutput"
	if strings.EqualFold(mode, "Advanced") {
		cat = "AdvOut"
	}
	f, err := c.ProfileParameter(ctx, cat, "RecFormat2")
	if err == nil && f == "" {
		f, err = c.ProfileParameter(ctx, cat, "RecFormat") // OBS before 30
	}
	return strings.ToLower(f), err
}

// Playable reports whether a browser can play and seek recordings in this format well.
func Playable(format string) bool {
	switch format {
	case "hybrid_mp4", "mp4", "fragmented_mp4", "mov", "hybrid_mov", "fragmented_mov":
		return true
	}
	return false
}

// RecordState is the data of the RecordStateChanged event.
type RecordState struct {
	Active bool   `json:"outputActive"`
	State  string `json:"outputState"` // e.g. OBS_WEBSOCKET_OUTPUT_STARTED, …_STOPPED
	Path   string `json:"outputPath"`
}

// Record states.
const (
	StateStarted  = "OBS_WEBSOCKET_OUTPUT_STARTED"
	StateStopped  = "OBS_WEBSOCKET_OUTPUT_STOPPED"
	StatePaused   = "OBS_WEBSOCKET_OUTPUT_PAUSED"
	StateResumed  = "OBS_WEBSOCKET_OUTPUT_RESUMED"
	StateStarting = "OBS_WEBSOCKET_OUTPUT_STARTING"
	StateStopping = "OBS_WEBSOCKET_OUTPUT_STOPPING"
)

// ParseRecordState reads a RecordStateChanged event.
func ParseRecordState(e Event) (RecordState, bool) {
	var s RecordState
	if e.Type != "RecordStateChanged" || json.Unmarshal(e.Data, &s) != nil {
		return s, false
	}
	return s, true
}

// ParseRecordFile reads a RecordFileChanged event (a split: OBS goes on in a new file).
func ParseRecordFile(e Event) (string, bool) {
	var s struct {
		Path string `json:"newOutputPath"`
	}
	if e.Type != "RecordFileChanged" || json.Unmarshal(e.Data, &s) != nil {
		return "", false
	}
	return s.Path, true
}

// ParseStreamActive reads a StreamStateChanged event: whether OBS streams now.
func ParseStreamActive(e Event) (active, ok bool) {
	var s struct {
		Active bool `json:"outputActive"`
	}
	if e.Type != "StreamStateChanged" || json.Unmarshal(e.Data, &s) != nil {
		return false, false
	}
	return s.Active, true
}

// Scenes returns the scene shown now and every scene's name.
func (c *Client) Scenes(ctx context.Context) (string, []string, error) {
	var r struct {
		Current string `json:"currentProgramSceneName"`
		Scenes  []struct {
			Name string `json:"sceneName"`
		} `json:"scenes"`
	}
	if err := c.Request(ctx, "GetSceneList", nil, &r); err != nil {
		return "", nil, err
	}
	names := make([]string, 0, len(r.Scenes))
	for i := len(r.Scenes) - 1; i >= 0; i-- { // OBS lists them bottom up
		names = append(names, r.Scenes[i].Name)
	}
	return r.Current, names, nil
}

// SetScene shows a scene (the program output, which is what OBS records and streams).
func (c *Client) SetScene(ctx context.Context, name string) error {
	return c.Request(ctx, "SetCurrentProgramScene", map[string]any{"sceneName": name}, nil)
}

// CreateScene adds an empty scene.
func (c *Client) CreateScene(ctx context.Context, name string) error {
	return c.Request(ctx, "CreateScene", map[string]any{"sceneName": name}, nil)
}

// AddToScene shows an existing source in a scene (the same source, not a copy) and returns the
// scene item's id.
func (c *Client) AddToScene(ctx context.Context, scene, source string) (int, error) {
	var r struct {
		ID int `json:"sceneItemId"`
	}
	err := c.Request(ctx, "CreateSceneItem", map[string]any{"sceneName": scene, "sourceName": source, "sceneItemEnabled": true}, &r)
	return r.ID, err
}

// Canvas returns the size of OBS's picture (Settings → Video → Base (Canvas) Resolution).
func (c *Client) Canvas(ctx context.Context) (int, int, error) {
	var r struct {
		W int `json:"baseWidth"`
		H int `json:"baseHeight"`
	}
	err := c.Request(ctx, "GetVideoSettings", nil, &r)
	return r.W, r.H, err
}

// Output returns the size OBS records and streams (Settings → Video → Output (Scaled) Resolution).
func (c *Client) Output(ctx context.Context) (int, int, error) {
	var r struct {
		W int `json:"outputWidth"`
		H int `json:"outputHeight"`
	}
	err := c.Request(ctx, "GetVideoSettings", nil, &r)
	return r.W, r.H, err
}

// SourceSize returns a source's own picture size, read from a scene that shows it (obs-websocket has
// no other way to ask); 0 × 0 when no scene has it or the source shows nothing now.
func (c *Client) SourceSize(ctx context.Context, source string) (int, int, error) {
	_, scenes, err := c.Scenes(ctx)
	if err != nil {
		return 0, 0, err
	}
	for _, sc := range scenes {
		var id struct {
			ID int `json:"sceneItemId"`
		}
		if c.Request(ctx, "GetSceneItemId", map[string]any{"sceneName": sc, "sourceName": source}, &id) != nil {
			continue // not in this scene
		}
		var tr struct {
			T struct {
				W float64 `json:"sourceWidth"`
				H float64 `json:"sourceHeight"`
			} `json:"sceneItemTransform"`
		}
		if err := c.Request(ctx, "GetSceneItemTransform", map[string]any{"sceneName": sc, "sceneItemId": id.ID}, &tr); err != nil {
			return 0, 0, err
		}
		if tr.T.W > 0 && tr.T.H > 0 {
			return int(tr.T.W), int(tr.T.H), nil
		}
	}
	return 0, 0, nil
}

// FitToCanvas scales a scene item to fill a w × h picture, keeping its shape (centred).
func (c *Client) FitToCanvas(ctx context.Context, scene string, item, w, h int) error {
	return c.Request(ctx, "SetSceneItemTransform", map[string]any{"sceneName": scene, "sceneItemId": item,
		"sceneItemTransform": map[string]any{"boundsType": "OBS_BOUNDS_SCALE_INNER", "boundsWidth": float64(w), "boundsHeight": float64(h),
			"boundsAlignment": 0, "alignment": 5, "positionX": 0.0, "positionY": 0.0}}, nil) // alignment 5 = top left
}

// Input is one of OBS's sources (game capture, window capture, camera, …).
type Input struct {
	Name string `json:"inputName"`
	Kind string `json:"inputKind"`
}

// Inputs lists OBS's sources.
func (c *Client) Inputs(ctx context.Context) ([]Input, error) {
	var r struct {
		Inputs []Input `json:"inputs"`
	}
	err := c.Request(ctx, "GetInputList", nil, &r)
	return r.Inputs, err
}

// InputKinds lists the kinds of source OBS can make, such as "window_capture" (plugins add theirs).
func (c *Client) InputKinds(ctx context.Context) ([]string, error) {
	var r struct {
		Kinds []string `json:"inputKinds"`
	}
	err := c.Request(ctx, "GetInputKindList", map[string]any{"unversioned": true}, &r)
	return r.Kinds, err
}

// NotFound tells whether OBS refused a request because the source, scene or filter named in it is not there.
func NotFound(err error) bool {
	var re *RequestError
	return errors.As(err, &re) && re.Code == 600
}

// FilterKinds lists the kinds of filter OBS has (plugins add theirs; obs-websocket 5.4).
func (c *Client) FilterKinds(ctx context.Context) ([]string, error) {
	var r struct {
		Kinds []string `json:"sourceFilterKinds"`
	}
	err := c.Request(ctx, "GetSourceFilterKindList", nil, &r)
	return r.Kinds, err
}

// FilterExists reports whether a source has a filter of that name.
func (c *Client) FilterExists(ctx context.Context, source, filter string) (bool, error) {
	err := c.Request(ctx, "GetSourceFilter", map[string]any{"sourceName": source, "filterName": filter}, nil)
	var re *RequestError
	if errors.As(err, &re) && re.Code == 600 { // ResourceNotFound
		return false, nil
	}
	return err == nil, err
}

// CreateFilter adds a filter to a source.
func (c *Client) CreateFilter(ctx context.Context, source, filter, kind string, settings map[string]any) error {
	return c.Request(ctx, "CreateSourceFilter", map[string]any{"sourceName": source, "filterName": filter, "filterKind": kind, "filterSettings": settings}, nil)
}

// SetFilterSettings changes some settings of a filter (the others stay).
func (c *Client) SetFilterSettings(ctx context.Context, source, filter string, settings map[string]any) error {
	return c.Request(ctx, "SetSourceFilterSettings", map[string]any{"sourceName": source, "filterName": filter, "filterSettings": settings, "overlay": true}, nil)
}

// Vendor calls a request a plugin added to obs-websocket. A plugin's own error ("error" in its
// answer, or success false) is returned as an error.
func (c *Client) Vendor(ctx context.Context, vendor, typ string, data map[string]any) (map[string]any, error) {
	var r struct {
		Data map[string]any `json:"responseData"`
	}
	if err := c.Request(ctx, "CallVendorRequest", map[string]any{"vendorName": vendor, "requestType": typ, "requestData": data}, &r); err != nil {
		return nil, err
	}
	if msg, _ := r.Data["error"].(string); msg != "" {
		return r.Data, fmt.Errorf("%s %s: %s", vendor, typ, msg)
	}
	if ok, has := r.Data["success"].(bool); has && !ok {
		return r.Data, fmt.Errorf("%s %s failed", vendor, typ)
	}
	return r.Data, nil
}

// CreateInput adds a new source to a scene and returns its scene item id.
func (c *Client) CreateInput(ctx context.Context, scene, name, kind string, settings map[string]any) (int, error) {
	var r struct {
		ID int `json:"sceneItemId"`
	}
	err := c.Request(ctx, "CreateInput", map[string]any{"sceneName": scene, "inputName": name, "inputKind": kind, "inputSettings": settings, "sceneItemEnabled": true}, &r)
	return r.ID, err
}

// SetInputSettings changes some settings of a source (the others stay).
func (c *Client) SetInputSettings(ctx context.Context, name string, settings map[string]any) error {
	return c.Request(ctx, "SetInputSettings", map[string]any{"inputName": name, "inputSettings": settings, "overlay": true}, nil)
}

// SceneItem is one source shown in a scene.
type SceneItem struct {
	ID     int    `json:"sceneItemId"`
	Source string `json:"sourceName"`
}

// SceneItems lists the sources a scene shows.
func (c *Client) SceneItems(ctx context.Context, scene string) ([]SceneItem, error) {
	var r struct {
		Items []SceneItem `json:"sceneItems"`
	}
	err := c.Request(ctx, "GetSceneItemList", map[string]any{"sceneName": scene}, &r)
	return r.Items, err
}

// RemoveSceneItem takes a source out of one scene (the source itself stays).
func (c *Client) RemoveSceneItem(ctx context.Context, scene string, item int) error {
	return c.Request(ctx, "RemoveSceneItem", map[string]any{"sceneName": scene, "sceneItemId": item}, nil)
}

// RemoveFilter deletes a filter from a source.
func (c *Client) RemoveFilter(ctx context.Context, source, filter string) error {
	return c.Request(ctx, "RemoveSourceFilter", map[string]any{"sourceName": source, "filterName": filter}, nil)
}

// ReplaceFilterSettings sets all settings of a filter: the ones not given go back to their defaults.
func (c *Client) ReplaceFilterSettings(ctx context.Context, source, filter string, settings map[string]any) error {
	return c.Request(ctx, "SetSourceFilterSettings", map[string]any{"sourceName": source, "filterName": filter, "filterSettings": settings, "overlay": false}, nil)
}

// RecordEncoder returns the id of the video encoder OBS records with (e.g. "obs_nvenc_h264_tex", or a
// Simple-mode name such as "nvenc"); "" when unknown.
func (c *Client) RecordEncoder(ctx context.Context) (string, error) {
	mode, err := c.ProfileParameter(ctx, "Output", "Mode")
	if err != nil {
		return "", err
	}
	if mode == "Advanced" {
		enc, err := c.ProfileParameter(ctx, "AdvOut", "RecEncoder")
		if err == nil && (enc == "" || enc == "none") { // records with the stream's encoder
			enc, err = c.ProfileParameter(ctx, "AdvOut", "Encoder")
		}
		return enc, err
	}
	if q, _ := c.ProfileParameter(ctx, "SimpleOutput", "RecQuality"); q == "Stream" {
		return c.ProfileParameter(ctx, "SimpleOutput", "StreamEncoder")
	}
	return c.ProfileParameter(ctx, "SimpleOutput", "RecEncoder")
}
