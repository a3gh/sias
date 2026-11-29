package bridge

import (
	"encoding/json"
	"io"
	"testing"
	"time"
)

// Simuliert Brave: schreibt Native-Messaging-Rahmen auf stdin des Hosts und liest stdout.
func TestRelay(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	srv, err := Listen()
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	inR, inW := io.Pipe()   // Brave → Host
	outR, outW := io.Pipe() // Host → Brave
	done := make(chan struct{})
	go func() { _ = RunHost(inR, outW); outW.Close(); close(done) }()

	// Erweiterung meldet sich.
	if err := writeNative(inW, []byte(`{"event":"hello","version":"0.1.0"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.WaitHello(3 * time.Second); err != nil {
		t.Fatal(err)
	}

	// Erweiterung beantwortet jeden Befehl mit ok.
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

	// Brave schließt stdin → Host beendet sich.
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
