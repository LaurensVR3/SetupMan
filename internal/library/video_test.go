package library

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"setupman/internal/game"
	"setupman/internal/obs/obstest"
	"setupman/internal/settings"
	"setupman/internal/store"
)

// Tests never use the real Recycle Bin: an empty recording of a test is simply removed.
func init() { videoToBin = os.Remove }

// An auto-mode session: recording starts when the car leaves the pits, every lap is placed in the
// video at its line crossing, lap chapters are added, and the recording stops when the session ends.
func TestVideoAutoRecording(t *testing.T) {
	folder := setupFolder(t)
	g := &fakeGame{installed: true, folder: folder, live: game.LiveUnknown}
	l, st := newLib(t, g)
	obsDir, videoDir := t.TempDir(), t.TempDir()
	fake, err := obstest.Start(obsDir)
	if err != nil {
		t.Fatal(err)
	}
	defer fake.Close()
	fake.Password = "pw"
	s := st.Load()
	s.Video = settings.VideoDefaults()
	s.Video.Enabled, s.Video.Address, s.Video.Password, s.Video.Folder = true, fake.Addr(), "pw", videoDir
	if err := st.Save(s); err != nil {
		t.Fatal(err)
	}
	l.Apply()
	waitFor(t, "the connection to OBS", func() bool { return l.VideoStatus().Connected })
	if vs := l.VideoStatus(); !vs.Playable || !vs.Chapters || vs.Recording {
		t.Fatalf("status %+v", vs)
	}

	tel := func(laps, lastMs, curMs int, inPit bool) game.Telemetry {
		return game.Telemetry{Live: true, Session: "practice", Car: "ferrari_296_gt3", Track: "Spa", CompletedLaps: laps,
			LastLapMs: lastMs, CurrentLapMs: curMs, CurrentKnown: true, InPit: inPit, PitLaneKnown: true, InPitLane: inPit,
			Fuel: 30, TC: 4, ABS: 3, Map: 1}
	}
	feed := func(tl game.Telemetry, running bool) time.Time {
		at := time.Now()
		l.feedTelemetry(g, tl, running)
		l.videoFeed(g, tl, running, at)
		return at
	}
	feed(tel(0, 0, 0, true), true) // in the pit box: no recording yet
	time.Sleep(50 * time.Millisecond)
	if fake.Recording() {
		t.Fatal("recording started in the pits")
	}
	feed(tel(0, 0, 100, false), true) // leaves the pits
	waitFor(t, "the recording to start", func() bool { return l.VideoStatus().Recording })
	if !l.VideoStatus().Owned {
		t.Fatal("SetupMan's own recording is not marked as owned")
	}
	time.Sleep(400 * time.Millisecond)
	feed(tel(1, 300, 40, false), true) // lap 1 (300 ms) ended 40 ms ago
	time.Sleep(350 * time.Millisecond)
	at2 := feed(tel(2, 320, 20, false), true) // lap 2 (320 ms) ended 20 ms ago
	waitFor(t, "two laps placed", func() bool { return l.VideoStatus().Laps == 2 })

	feed(tel(2, 320, 0, false), false) // the game closes
	waitFor(t, "the recording to stop", func() bool { return !l.VideoStatus().Recording })
	if fake.Recording() {
		t.Fatal("OBS still records")
	}
	files, err := l.db.VideoFilesByStatus(store.VideoDone)
	if err != nil || len(files) != 1 {
		t.Fatalf("finished recordings %v, %v", files, err)
	}
	f := files[0]
	if filepath.Dir(f.Path) != videoDir || !f.Owned || f.Format != "hybrid_mp4" {
		t.Fatalf("file %+v (want it in %s)", f, videoDir)
	}
	if _, err := os.Stat(f.Path); err != nil {
		t.Fatal(err)
	}
	laps, _ := l.db.VideoLapsOfFile(f.ID)
	if len(laps) != 2 {
		t.Fatalf("laps %+v", laps)
	}
	// lap 2 started at at2 - 20 ms - 320 ms; its video time is that minus the first frame's time
	want := at2.Add(-340 * time.Millisecond).Sub(f.Zero).Milliseconds()
	if d := laps[1].StartMs - want; d < -60 || d > 60 {
		t.Errorf("lap 2 at %d ms in the video, want about %d", laps[1].StartMs, want)
	}
	if d := laps[1].StartMs - laps[0].StartMs; d < 300 || d > 420 {
		t.Errorf("lap 1 to lap 2: %d ms, want about 320", d)
	}
	if len(fake.Chapters) != 2 || fake.Chapters[0] != "Lap 2" || fake.Chapters[1] != "Lap 3" {
		t.Errorf("chapters %v", fake.Chapters)
	}
	vids, err := l.LapVideos([]int64{laps[1].LapID})
	if err != nil || !vids[laps[1].LapID].Ready {
		t.Fatalf("lap videos %+v, %v", vids, err)
	}
	if p, err := l.VideoPath(f.ID); err != nil || p != f.Path {
		t.Fatalf("video path %q, %v", p, err)
	}

	// auto sync (D-306) stores the correction and how it was found; the lap shows both and moves with it
	if v := vids[laps[1].LapID]; v.Sync != "" || v.DelayMs != 0 {
		t.Fatalf("a new recording is synced already: %+v", v)
	}
	if err := l.SetVideoDelay(f.ID, -1180, "auto"); err != nil {
		t.Fatal(err)
	}
	if err := l.SetVideoDelay(f.ID, 0, "guess"); err == nil {
		t.Error("an unknown way of syncing was accepted")
	}
	vids, _ = l.LapVideos([]int64{laps[1].LapID})
	if v := vids[laps[1].LapID]; v.Sync != "auto" || v.DelayMs != -1180 || v.StartMs != laps[1].StartMs-1180 {
		t.Errorf("after auto sync: %+v (placed at %d)", v, laps[1].StartMs)
	}
}

// A recording the user started in OBS is used for laps but never stopped by SetupMan.
func TestVideoUsersRecordingIsLeftAlone(t *testing.T) {
	folder := setupFolder(t)
	g := &fakeGame{installed: true, folder: folder, live: game.LiveUnknown}
	l, st := newLib(t, g)
	fake, err := obstest.Start(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer fake.Close()
	fake.StartByUser()
	s := st.Load()
	s.Video.Enabled, s.Video.Address, s.Video.Folder = true, fake.Addr(), t.TempDir()
	if err := st.Save(s); err != nil {
		t.Fatal(err)
	}
	l.Apply()
	waitFor(t, "the user's recording to be seen", func() bool { vs := l.VideoStatus(); return vs.Recording && !vs.Owned })
	tl := game.Telemetry{Live: true, Session: "practice", Car: "ferrari_296_gt3", Track: "Spa", Fuel: 30, CurrentKnown: true}
	l.feedTelemetry(g, tl, true)
	l.videoFeed(g, tl, true, time.Now())
	l.feedTelemetry(g, tl, false)
	l.videoFeed(g, tl, false, time.Now())
	time.Sleep(100 * time.Millisecond)
	if !fake.Recording() {
		t.Fatal("SetupMan stopped the user's recording")
	}
	if err := l.VideoRecord(false); err == nil {
		t.Fatal("stopping the user's recording by hand was not refused")
	}
}

// Manual mode: nothing starts by itself; the web page button starts and stops the recording.
func TestVideoManual(t *testing.T) {
	folder := setupFolder(t)
	g := &fakeGame{installed: true, folder: folder, live: game.LiveUnknown}
	l, st := newLib(t, g)
	fake, err := obstest.Start(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer fake.Close()
	s := st.Load()
	s.Video.Enabled, s.Video.Mode, s.Video.Address, s.Video.Folder = true, settings.VideoManual, fake.Addr(), t.TempDir()
	if err := st.Save(s); err != nil {
		t.Fatal(err)
	}
	l.Apply()
	tl := game.Telemetry{Live: true, Session: "practice", Car: "ferrari_296_gt3", Track: "Spa", Fuel: 30}
	l.feedTelemetry(g, tl, true)
	l.videoFeed(g, tl, true, time.Now())
	time.Sleep(100 * time.Millisecond)
	if fake.Recording() {
		t.Fatal("manual mode started a recording by itself")
	}
	if err := l.VideoRecord(true); err != nil {
		t.Fatal(err)
	}
	if !fake.Recording() || !l.VideoStatus().Owned {
		t.Fatal("the recording did not start")
	}
	if err := l.VideoRecord(false); err != nil {
		t.Fatal(err)
	}
	if fake.Recording() {
		t.Fatal("the recording did not stop")
	}
}

// A rally stage has no pits (D-293): auto mode records from the start line until the run is over,
// keeps recording through a pause during the run, and starts again for the next run.
func TestVideoRallyStage(t *testing.T) {
	old := videoPitStop
	videoPitStop = 300 * time.Millisecond
	defer func() { videoPitStop = old }()
	g := &fakeGame{installed: true, folder: setupFolder(t), live: game.LiveUnknown}
	l, st := newLib(t, g)
	fake, err := obstest.Start(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer fake.Close()
	s := st.Load()
	s.Video = settings.VideoDefaults()
	s.Video.Enabled, s.Video.Address, s.Video.Folder = true, fake.Addr(), t.TempDir()
	st.Save(s)
	l.Apply()
	waitFor(t, "the connection to OBS", func() bool { return l.VideoStatus().Connected })

	tel := func(live bool, done, lastMs, curMs int) game.Telemetry {
		return game.Telemetry{Live: live, Session: "stage", Stage: true, Car: "ferrari_296_gt3", Track: "Spa", CompletedLaps: done,
			LastLapMs: lastMs, CurrentLapMs: curMs, CurrentKnown: true, TC: -1, ABS: -1, Map: -1}
	}
	feed := func(tl game.Telemetry) {
		l.feedTelemetry(g, tl, true)
		l.videoFeed(g, tl, true, time.Now())
		time.Sleep(20 * time.Millisecond)
	}
	feed(tel(true, 0, 0, 0)) // on the start line: the session begins, recording starts before the clock runs
	waitFor(t, "the recording to start on the start line", func() bool { return l.VideoStatus().Recording })
	for ms := 100; ms <= 600; ms += 100 {
		feed(tel(true, 0, 0, ms))
	}
	for i := 0; i < 25; i++ { // paused during the run, longer than the stop time
		feed(tel(false, 0, 0, 600))
	}
	if !l.VideoStatus().Recording {
		t.Fatal("a pause during the run stopped the recording")
	}
	feed(tel(true, 0, 0, 700))
	finish := tel(true, 1, 300, 0)                            // finish (a 300 ms run, shorter than the time since the start), crossed 150 ms before
	finish.LapEndAt = time.Now().Add(-150 * time.Millisecond) // SetupMan saw it: the game timed it (D-305)
	feed(finish)
	waitFor(t, "the stage run placed", func() bool { return l.VideoStatus().Laps == 1 })
	for i := 0; i < 25 && l.VideoStatus().Recording; i++ { // standing after the finish
		feed(tel(true, 1, 300, 0))
	}
	waitFor(t, "the recording to stop after the finish", func() bool { return !l.VideoStatus().Recording })
	for i := 0; i < 5; i++ { // the menu
		feed(tel(false, 1, 300, 0))
	}
	if l.VideoStatus().Recording {
		t.Fatal("recording in the menu")
	}
	feed(tel(true, 1, 300, 0)) // the next run on the start line
	waitFor(t, "the next run's recording", func() bool { return l.VideoStatus().Recording })
	files, _ := l.db.VideoFilesByStatus(store.VideoDone)
	if len(files) != 1 {
		t.Fatalf("finished recordings: %d", len(files))
	}
	laps, _ := l.db.VideoLapsOfFile(files[0].ID)
	if len(laps) != 1 || laps[0].LapMs != 300 || laps[0].StartMs < 0 {
		t.Fatalf("stage run in the video: %+v", laps)
	}
	if want := finish.LapEndAt.Add(-300 * time.Millisecond).Sub(files[0].Zero).Milliseconds(); laps[0].StartMs < want-1 || laps[0].StartMs > want+1 {
		t.Errorf("the run starts at %d ms in the video, want %d (by the finish the game timed)", laps[0].StartMs, want)
	}
}

// Auto mode (D-299): back in the menus for a short while stops a practice recording, and a
// recording started by hand in the garage is not stopped before the car has been out.
func TestVideoMenuStop(t *testing.T) {
	old := videoPitStop
	videoPitStop = 300 * time.Millisecond
	defer func() { videoPitStop = old }()
	g := &fakeGame{installed: true, folder: setupFolder(t), live: game.LiveUnknown}
	l, st := newLib(t, g)
	fake, err := obstest.Start(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer fake.Close()
	s := st.Load()
	s.Video = settings.VideoDefaults()
	s.Video.Enabled, s.Video.Address, s.Video.Folder = true, fake.Addr(), t.TempDir()
	st.Save(s)
	l.Apply()
	waitFor(t, "the connection to OBS", func() bool { return l.VideoStatus().Connected })

	tel := func(live, inPit bool, curMs int) game.Telemetry {
		return game.Telemetry{Live: live, Session: "practice", Car: "ferrari_296_gt3", Track: "Spa", CurrentLapMs: curMs, CurrentKnown: true,
			InPit: inPit, PitLaneKnown: true, InPitLane: inPit, Fuel: 30, TC: 4, ABS: 3, Map: 1}
	}
	feed := func(tl game.Telemetry) {
		l.feedTelemetry(g, tl, true)
		l.videoFeed(g, tl, true, time.Now())
		time.Sleep(20 * time.Millisecond)
	}
	// started by hand in the garage menu: stays on (the car has not been out yet)
	feed(tel(false, true, 0))
	if err := l.VideoRecord(true); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 25; i++ {
		feed(tel(false, true, 0))
	}
	if !l.VideoStatus().Recording {
		t.Fatal("a recording started by hand in the garage was stopped before the car went out")
	}
	feed(tel(true, false, 100)) // out on track
	for i := 0; i < 5; i++ {
		feed(tel(true, false, 200+i*20))
	}
	feed(tel(false, false, 400)) // back to the menus
	if !l.VideoStatus().Recording {
		t.Fatal("stopped at once in the menus")
	}
	for i := 0; i < 25 && l.VideoStatus().Recording; i++ {
		feed(tel(false, false, 400))
	}
	if l.VideoStatus().Recording || fake.Recording() {
		t.Fatal("the recording went on in the menus")
	}
}

// Auto mode: driving down the pit lane (a drive-through) does not stop a practice recording after the
// short box time; the pit box does (cloud review 2026-12-08).
func TestVideoPitLane(t *testing.T) {
	oldBox, oldLane := videoPitStop, videoPitLane
	videoPitStop, videoPitLane = 200*time.Millisecond, 3*time.Second
	defer func() { videoPitStop, videoPitLane = oldBox, oldLane }()
	g := &fakeGame{installed: true, folder: setupFolder(t), live: game.LiveUnknown}
	l, st := newLib(t, g)
	fake, err := obstest.Start(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer fake.Close()
	s := st.Load()
	s.Video = settings.VideoDefaults()
	s.Video.Enabled, s.Video.Address, s.Video.Folder = true, fake.Addr(), t.TempDir()
	st.Save(s)
	l.Apply()
	waitFor(t, "the connection to OBS", func() bool { return l.VideoStatus().Connected })

	tel := func(box, lane bool, curMs int) game.Telemetry {
		return game.Telemetry{Live: true, Session: "practice", Car: "ferrari_296_gt3", Track: "Spa", CurrentLapMs: curMs, CurrentKnown: true,
			InPit: box, PitLaneKnown: true, InPitLane: lane, Fuel: 30, TC: 4, ABS: 3, Map: 1}
	}
	feed := func(tl game.Telemetry) {
		l.feedTelemetry(g, tl, true)
		l.videoFeed(g, tl, true, time.Now())
		time.Sleep(20 * time.Millisecond)
	}
	feed(tel(false, false, 100))
	waitFor(t, "the recording to start", func() bool { return l.VideoStatus().Recording })
	for i := 0; i < 5; i++ {
		feed(tel(false, false, 200+i*20))
	}
	for i := 0; i < 25; i++ { // 0.5 s down the pit lane, longer than the box time
		feed(tel(false, true, 400+i*20))
	}
	if !l.VideoStatus().Recording {
		t.Fatal("driving down the pit lane stopped the recording")
	}
	for i := 0; i < 25 && l.VideoStatus().Recording; i++ { // in the box
		feed(tel(true, true, 900))
	}
	if l.VideoStatus().Recording {
		t.Fatal("the recording went on in the pit box")
	}
}

// OBS splits the recording: the new file starts at the split. OBS's running time still counts from the
// first file, which must not move the new file's start back (cloud review 2026-12-08).
func TestVideoSplitFile(t *testing.T) {
	oldFrom := videoAnchorFrom
	videoAnchorFrom = 0
	defer func() { videoAnchorFrom = oldFrom }()
	g := &fakeGame{installed: true, folder: setupFolder(t), live: game.LiveUnknown}
	l, st := newLib(t, g)
	fake, err := obstest.Start(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer fake.Close()
	s := st.Load()
	s.Video = settings.VideoDefaults()
	s.Video.Enabled, s.Video.Address, s.Video.Folder = true, fake.Addr(), t.TempDir()
	st.Save(s)
	l.Apply()
	waitFor(t, "the connection to OBS", func() bool { return l.VideoStatus().Connected })
	tel := func(curMs int) game.Telemetry {
		return game.Telemetry{Live: true, Session: "practice", Car: "ferrari_296_gt3", Track: "Spa", CurrentLapMs: curMs, CurrentKnown: true,
			PitLaneKnown: true, Fuel: 30, TC: 4, ABS: 3, Map: 1}
	}
	feed := func(curMs int) {
		l.feedTelemetry(g, tel(curMs), true)
		l.videoFeed(g, tel(curMs), true, time.Now())
		time.Sleep(20 * time.Millisecond)
	}
	feed(100)
	waitFor(t, "the recording to start", func() bool { return l.VideoStatus().Recording })
	for i := 0; i < 50; i++ { // 1 s of the first file
		feed(200 + i*20)
	}
	split := time.Now()
	fake.Split()
	time.Sleep(100 * time.Millisecond)
	for i := 0; i < 2*videoDriftN+5; i++ {
		feed(1300 + i*20)
	}
	files, _ := l.db.VideoFilesByStatus(store.VideoRecording)
	if len(files) != 1 {
		t.Fatalf("recordings going on: %d", len(files))
	}
	if d := files[0].Zero.Sub(split); d < -50*time.Millisecond || d > 500*time.Millisecond {
		t.Errorf("the split file starts %v from the split", d)
	}
}

// An auto-mode recording without a single lap (out and back in, a results screen that still runs the car) goes
// to the Recycle Bin; one the user started is kept (D-312).
func TestVideoEmptyRecordingToBin(t *testing.T) {
	oldBox, oldAfter, oldBin := videoPitStop, videoBinAfter, videoToBin
	binned := make(chan string, 4)
	videoPitStop, videoBinAfter = 200*time.Millisecond, 10*time.Millisecond
	dir := t.TempDir()
	videoToBin = func(path string) error {
		if strings.HasPrefix(path, dir) { // an earlier test's recording may still be on its way to the bin
			binned <- path
		}
		return nil
	}
	defer func() { videoPitStop, videoBinAfter, videoToBin = oldBox, oldAfter, oldBin }()
	g := &fakeGame{installed: true, folder: setupFolder(t), live: game.LiveUnknown}
	l, st := newLib(t, g)
	fake, err := obstest.Start(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer fake.Close()
	s := st.Load()
	s.Video = settings.VideoDefaults()
	s.Video.Enabled, s.Video.Address, s.Video.Folder = true, fake.Addr(), dir
	st.Save(s)
	l.Apply()
	waitFor(t, "the connection to OBS", func() bool { return l.VideoStatus().Connected })

	tel := func(box bool, curMs int) game.Telemetry {
		return game.Telemetry{Live: true, Session: "practice", Car: "ferrari_296_gt3", Track: "Spa", CurrentLapMs: curMs, CurrentKnown: true,
			InPit: box, PitLaneKnown: true, InPitLane: box, Fuel: 30, TC: 4, ABS: 3, Map: 1}
	}
	feed := func(tl game.Telemetry) {
		l.feedTelemetry(g, tl, true)
		l.videoFeed(g, tl, true, time.Now())
		time.Sleep(20 * time.Millisecond)
	}
	feed(tel(false, 100))
	waitFor(t, "the recording to start", func() bool { return l.VideoStatus().Recording })
	for i := 0; i < 5; i++ {
		feed(tel(false, 200+i*20))
	}
	for i := 0; i < 30 && l.VideoStatus().Recording; i++ {
		feed(tel(true, 400))
	}
	if l.VideoStatus().Recording {
		t.Fatal("the recording went on in the pit box")
	}
	select {
	case p := <-binned:
		if p == "" {
			t.Fatal("no path")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the recording without laps was not moved to the Recycle Bin")
	}
	waitFor(t, "the recording to be marked deleted", func() bool {
		files, _ := l.db.VideoFilesByStatus(store.VideoDeleted)
		return len(files) == 1
	})

	// started by hand: kept, laps or not
	if err := l.VideoRecord(true); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the recording by hand to start", func() bool { return l.VideoStatus().Recording })
	if err := l.VideoRecord(false); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the recording by hand to stop", func() bool { return !l.VideoStatus().Recording })
	select {
	case p := <-binned:
		t.Fatalf("a recording started by hand went to the Recycle Bin: %s", p)
	case <-time.After(300 * time.Millisecond):
	}
}
