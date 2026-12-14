package bridge

import (
	"encoding/json"
	"errors"
	"io"
	"testing"
	"time"
)

// Simulates Brave: writes native messaging frames to the host's stdin and reads stdout.
func TestRelay(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	srv, err := Listen()
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	inR, inW := io.Pipe()   // Brave → host
	outR, outW := io.Pipe() // host → Brave
	done := make(chan struct{})
	go func() { _ = RunHost(inR, outW); outW.Close(); close(done) }()

	// The extension signs on.
	if err := writeNative(inW, []byte(`{"event":"hello","version":"0.1.0"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.WaitHello(3*time.Second, nil); err != nil {
		t.Fatal(err)
	}

	// The extension answers every command with ok.
	go func() {
		for {
			b, err := readNative(outR)
			if err != nil {
				return
			}
			var m map[string]any
			_ = json.Unmarshal(b, &m)
			resp, _ := json.Marshal(map[string]any{"id": m["id"], "ok": true, "echo": m["cmd"]})
			_ = writeNative(inW, resp)
		}
	}()
	r, err := srv.Call("links", map[string]any{"tabId": 1}, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if r["echo"] != "links" {
		t.Fatalf("Antwort: %v", r)
	}

	// Brave closes stdin → the host exits.
	inW.Close()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Host beendet sich nicht")
	}
}

func TestHostWithoutDaemonExits(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	r, w := io.Pipe()
	defer w.Close()
	if err := RunHost(r, io.Discard); err != nil {
		t.Fatal(err)
	}
}

// Two noise profiles sign on: only the one with the session's park page is accepted, and only
// it gets commands.
func TestWaitHelloPicksProfile(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	srv, err := Listen()
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	type ext struct {
		in  *io.PipeWriter
		out *io.PipeReader
	}
	start := func(hello string, name string) ext {
		inR, inW := io.Pipe()
		outR, outW := io.Pipe()
		go func() { _ = RunHost(inR, outW); outW.Close() }()
		if err := writeNative(inW, []byte(hello)); err != nil {
			t.Fatal(err)
		}
		go func() {
			for {
				b, err := readNative(outR)
				if err != nil {
					return
				}
				var m map[string]any
				_ = json.Unmarshal(b, &m)
				resp, _ := json.Marshal(map[string]any{"id": m["id"], "ok": true, "from": name})
				_ = writeNative(inW, resp)
			}
		}()
		return ext{inW, outR}
	}
	a := start(`{"event":"hello","build":14,"token":"A","parks":[7]}`, "A")
	defer a.in.Close()
	time.Sleep(100 * time.Millisecond)
	b := start(`{"event":"hello","build":14,"token":"B","parks":[7,42]}`, "B")
	defer b.in.Close()
	h, err := srv.WaitHello(3*time.Second, func(h Hello) bool { return h.HasPark(42) })
	if err != nil {
		t.Fatal(err)
	}
	if h.Token != "B" || srv.Token() != "B" {
		t.Fatalf("falsches Profil angenommen: %+v", h)
	}
	r, err := srv.Call("links", nil, 3*time.Second)
	if err != nil || r["from"] != "B" {
		t.Fatalf("Befehl ging an %v (%v)", r["from"], err)
	}
}

// If Brave crashes, the host ends: waiting and further commands get ErrLost at once.
func TestCallLost(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	srv, err := Listen()
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	go func() { _ = RunHost(inR, outW); outW.Close() }()
	if err := writeNative(inW, []byte(`{"event":"hello","build":14,"token":"A"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.WaitHello(3*time.Second, nil); err != nil {
		t.Fatal(err)
	}
	go func() {
		_, _ = readNative(outR) // command arrives, no answer: Brave dies
		inW.Close()
		for {
			if _, err := readNative(outR); err != nil {
				return
			}
		}
	}()
	t0 := time.Now()
	if _, err := srv.Call("links", nil, 10*time.Second); !errors.Is(err, ErrLost) {
		t.Fatalf("wartender Befehl: %v", err)
	}
	if time.Since(t0) > 3*time.Second {
		t.Errorf("ErrLost erst nach %s", time.Since(t0))
	}
	if _, err := srv.Call("links", nil, time.Second); !errors.Is(err, ErrLost) {
		t.Fatalf("weiterer Befehl: %v", err)
	}
}
