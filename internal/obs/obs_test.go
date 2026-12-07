package obs_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"setupman/internal/obs"
	"setupman/internal/obs/obstest"
)

func TestRecordingRoundTrip(t *testing.T) {
	srv, err := obstest.Start(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	srv.Password = "secret"
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if _, err := obs.Dial(ctx, srv.Addr(), "wrong"); !errors.Is(err, obs.ErrPassword) {
		t.Fatalf("wrong password: got %v", err)
	}
	c, err := obs.Dial(ctx, srv.Addr(), "secret")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	v, err := c.Version(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !v.AtLeast(30, 2) || !v.Has("CreateRecordChapter") || v.AtLeast(32, 0) {
		t.Fatalf("version: %+v", v)
	}
	f, err := c.RecordFormat(ctx)
	if err != nil || !obs.Playable(f) {
		t.Fatalf("format %q, %v", f, err)
	}
	if err := c.StartRecord(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case e := <-c.Events():
		s, ok := obs.ParseRecordState(e)
		if !ok || s.State != obs.StateStarted {
			t.Fatalf("event %+v", e)
		}
	case <-ctx.Done():
		t.Fatal("no RecordStateChanged event")
	}
	time.Sleep(30 * time.Millisecond)
	st, err := c.RecordStatus(ctx)
	if err != nil || !st.Active || st.DurationMs < 20 {
		t.Fatalf("status %+v, %v", st, err)
	}
	if err := c.RecordChapter(ctx, "Lap 1"); err != nil {
		t.Fatal(err)
	}
	var re *obs.RequestError
	if err := c.StartRecord(ctx); !errors.As(err, &re) {
		t.Fatalf("second start: %v", err)
	}
	p, err := c.StopRecord(ctx)
	if err != nil || p == "" {
		t.Fatalf("stop: %q, %v", p, err)
	}
	if got := srv.Chapters; len(got) != 1 || got[0] != "Lap 1" {
		t.Fatalf("chapters %v", got)
	}
	srv.Close()
	select {
	case <-c.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("connection did not end with the server")
	}
	if err := c.StartRecord(ctx); !errors.Is(err, obs.ErrClosed) {
		t.Fatalf("after close: %v", err)
	}
}

func TestNoServer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := obs.Dial(ctx, "127.0.0.1:1", ""); !errors.Is(err, obs.ErrNoServer) {
		t.Fatalf("got %v", err)
	}
}

func TestLargeMessage(t *testing.T) {
	// a long chapter name makes a frame with a 16-bit length both ways
	srv, err := obstest.Start(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := obs.Dial(ctx, srv.Addr(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	long := make([]byte, 70000)
	for i := range long {
		long[i] = 'a'
	}
	if err := c.RecordChapter(ctx, string(long)); err != nil {
		t.Fatal(err)
	}
	if len(srv.Chapters) != 1 || len(srv.Chapters[0]) != 70000 {
		t.Fatal("long chapter name not received whole")
	}
}
