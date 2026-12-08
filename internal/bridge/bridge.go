// Package bridge verbindet den sias-Daemon mit der Erweiterung im Rausch-Profil.
//
//	Erweiterung ⇄ (Native Messaging, stdin/stdout) ⇄ Host-Prozess ⇄ (Unix-Socket) ⇄ Daemon
//
// Den Host-Prozess startet Brave selbst; er reicht Nachrichten nur durch. Läuft kein Daemon,
// beendet sich der Host sofort, und die Erweiterung bleibt untätig.
package bridge

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sias/internal/state"
	"sync"
	"sync/atomic"
	"time"
)

// HostName muss mit HOST in extension/background.js übereinstimmen.
const HostName = "local.reading.helper"

// ExtensionBuild muss mit BUILD in extension/background.js übereinstimmen. Meldet sich eine
// ältere Erweiterung, lädt sias sie neu.
const ExtensionBuild = 35

// ParkTitle ist der Fenstertitel der Startseite der Erweiterung (park.html); die i3-Regel
// legt Fenster mit diesem Titel sofort ins Scratchpad.
const ParkTitle = "Reading Helper"

// ExtensionID ergibt sich aus dem öffentlichen Schlüssel in extension/manifest.json.
const ExtensionID = "encejepfeoefekmmfcnpcaejjlhemdnb"

// SocketPath liegt im flüchtigen Laufzeitverzeichnis des Nutzers.
func SocketPath() (string, error) {
	d, err := state.RuntimeDir() // Daemon und Native-Messaging-Host ermitteln denselben Namen
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "bridge.sock"), nil
}

// ---------- Host-Prozess (von Brave gestartet) ----------

// RunHost reicht Nachrichten zwischen Native Messaging (stdin/stdout) und dem Daemon-Socket durch.
func RunHost(stdin io.Reader, stdout io.Writer) error {
	sp, err := SocketPath()
	if err != nil {
		return err
	}
	conn, err := net.DialTimeout("unix", sp, 2*time.Second)
	if err != nil {
		return nil // kein Daemon: still beenden
	}
	defer conn.Close()

	errc := make(chan error, 2)
	go func() { // Erweiterung → Daemon
		for {
			msg, err := readNative(stdin)
			if err != nil {
				errc <- err
				return
			}
			if _, err := conn.Write(append(msg, '\n')); err != nil {
				errc <- err
				return
			}
		}
	}()
	go func() { // Daemon → Erweiterung
		sc := bufio.NewScanner(conn)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			if err := writeNative(stdout, sc.Bytes()); err != nil {
				errc <- err
				return
			}
		}
		errc <- io.EOF
	}()
	<-errc
	return nil
}

func readNative(r io.Reader) ([]byte, error) {
	var n uint32
	if err := binary.Read(r, binary.NativeEndian, &n); err != nil {
		return nil, err
	}
	if n > 1<<20 {
		return nil, fmt.Errorf("Nachricht zu groß: %d", n)
	}
	b := make([]byte, n)
	_, err := io.ReadFull(r, b)
	return b, err
}

func writeNative(w io.Writer, msg []byte) error {
	if err := binary.Write(w, binary.NativeEndian, uint32(len(msg))); err != nil {
		return err
	}
	_, err := w.Write(msg)
	return err
}

// Install schreibt das Native-Messaging-Manifest für Brave.
func Install(braveDataDir, exe string) (string, error) {
	d := filepath.Join(braveDataDir, "NativeMessagingHosts")
	if err := os.MkdirAll(d, 0o755); err != nil {
		return "", err
	}
	m := map[string]any{
		"name":            HostName,
		"description":     "Helper",
		"path":            exe,
		"type":            "stdio",
		"allowed_origins": []string{"chrome-extension://" + ExtensionID + "/"},
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	p := filepath.Join(d, HostName+".json")
	// Atomar: Brave liest die Datei bei jedem Start des Hosts.
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return p, err
	}
	return p, os.Rename(tmp, p)
}

// ---------- Daemon-Seite ----------

// Server nimmt die Verbindung des Host-Prozesses an und schickt Befehle an die Erweiterung.
//
// Mehrere Rausch-Profile haben dieselbe Erweiterung, und jede kann sich verbinden (z. B. wenn
// der Nutzer ein anderes Profil öffnet). Befehle gehen nur an die eine Verbindung, die
// WaitHello angenommen hat; Meldungen anderer Verbindungen werden verworfen.
type Server struct {
	ln     net.Listener
	mu     sync.Mutex
	conn   net.Conn   // angenommene Verbindung
	lost   bool       // angenommene Verbindung abgerissen (Brave beendet oder abgestürzt)
	all    []net.Conn // alle, zum Schließen
	token  string     // Profil-Kennung der angenommenen Erweiterung
	seq    atomic.Int64
	wait   map[int64]chan map[string]any
	hello  chan Hello
	events chan map[string]any
	closed chan struct{}
}

// Hello ist die Anmeldung einer Erweiterung: Build, Profil-Kennung (zufällig, je Profil fest)
// und die Startzeitpunkte der Park-Seiten, die in ihrem Profil offen sind.
type Hello struct {
	Build int
	Token string
	Parks []int64
	conn  net.Conn
}

// HasPark meldet, ob im Profil dieser Erweiterung die Park-Seite mit Startzeitpunkt t offen ist.
func (h Hello) HasPark(t int64) bool {
	for _, p := range h.Parks {
		if p == t {
			return true
		}
	}
	return false
}

// Listen öffnet den Socket.
func Listen() (*Server, error) {
	sp, err := SocketPath()
	if err != nil {
		return nil, err
	}
	_ = os.Remove(sp)
	ln, err := net.Listen("unix", sp)
	if err != nil {
		return nil, err
	}
	_ = os.Chmod(sp, 0o600)
	s := &Server{ln: ln, wait: map[int64]chan map[string]any{}, hello: make(chan Hello, 8), events: make(chan map[string]any, 16), closed: make(chan struct{})}
	go s.accept()
	return s, nil
}

func (s *Server) accept() {
	for {
		c, err := s.ln.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		s.all = append(s.all, c)
		s.mu.Unlock()
		go s.read(c)
	}
}

// ErrLost: Die Verbindung zur Erweiterung ist abgerissen; weitere Befehle sind zwecklos.
var ErrLost = errors.New("Verbindung zur Erweiterung abgerissen (Brave beendet?)")

func (s *Server) read(c net.Conn) {
	defer s.dropped(c)
	sc := bufio.NewScanner(c)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var m map[string]any
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			continue
		}
		if m["event"] == "hello" {
			h := Hello{conn: c}
			b, _ := m["build"].(float64)
			h.Build = int(b)
			h.Token, _ = m["token"].(string)
			ps, _ := m["parks"].([]any)
			for _, p := range ps {
				if f, ok := p.(float64); ok {
					h.Parks = append(h.Parks, int64(f))
				}
			}
			select {
			case s.hello <- h:
			default:
			}
			continue
		}
		s.mu.Lock()
		active := c == s.conn
		s.mu.Unlock()
		if !active {
			continue // andere Erweiterung (anderes Profil)
		}
		if ev, ok := m["event"].(string); ok && ev != "" {
			select {
			case s.events <- m:
			default:
			}
			continue
		}
		id, _ := m["id"].(float64)
		s.mu.Lock()
		ch := s.wait[int64(id)]
		delete(s.wait, int64(id))
		s.mu.Unlock()
		if ch != nil {
			ch <- m
		}
	}
}

// dropped: Endet die angenommene Verbindung, bekommen alle wartenden Befehle sofort ErrLost.
func (s *Server) dropped(c net.Conn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c != s.conn {
		return
	}
	s.conn, s.lost = nil, true
	for id, ch := range s.wait {
		ch <- map[string]any{"lost": true}
		delete(s.wait, id)
	}
}

// Events liefert Meldungen der Erweiterung, z. B. {"event":"foreign"}.
func (s *Server) Events() <-chan map[string]any { return s.events }

// WaitHello wartet auf die Anmeldung einer Erweiterung, die accept annimmt (nil: jede), und
// macht deren Verbindung zur aktiven. Andere Anmeldungen werden übergangen; ihre Verbindung
// bleibt bis Close offen, ohne Befehle zu bekommen.
func (s *Server) WaitHello(timeout time.Duration, accept func(Hello) bool) (Hello, error) {
	deadline := time.After(timeout)
	for {
		select {
		case h := <-s.hello:
			if accept != nil && !accept(h) {
				continue
			}
			s.mu.Lock()
			s.conn, s.token, s.lost = h.conn, h.Token, false
			s.mu.Unlock()
			return h, nil
		case <-deadline:
			return Hello{}, errors.New("Erweiterung hat sich nicht gemeldet (installiert und im Profil aktiviert?)")
		}
	}
}

// Token: Profil-Kennung der angenommenen Erweiterung.
func (s *Server) Token() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.token
}

// Call schickt einen Befehl und wartet auf die Antwort.
func (s *Server) Call(cmd string, args map[string]any, timeout time.Duration) (map[string]any, error) {
	id := s.seq.Add(1)
	msg := map[string]any{"id": id, "cmd": cmd}
	for k, v := range args {
		msg[k] = v
	}
	b, _ := json.Marshal(msg)
	ch := make(chan map[string]any, 1)
	s.mu.Lock()
	c := s.conn
	if c == nil {
		lost := s.lost
		s.mu.Unlock()
		if lost {
			return nil, ErrLost
		}
		return nil, errors.New("keine Verbindung zur Erweiterung")
	}
	s.wait[id] = ch
	s.mu.Unlock()
	if _, err := c.Write(append(b, '\n')); err != nil {
		s.dropped(c)
		return nil, fmt.Errorf("%w: %v", ErrLost, err)
	}
	select {
	case r := <-ch:
		if r["lost"] == true {
			return nil, ErrLost
		}
		if ok, _ := r["ok"].(bool); !ok {
			return r, fmt.Errorf("%s: %v", cmd, r["error"])
		}
		return r, nil
	case <-time.After(timeout):
		s.mu.Lock()
		delete(s.wait, id)
		s.mu.Unlock()
		return nil, fmt.Errorf("%s: keine Antwort", cmd)
	}
}

// Close beendet die Verbindung. Die Erweiterung schließt daraufhin alle ihre Fenster.
func (s *Server) Close() {
	s.ln.Close()
	s.mu.Lock()
	for _, c := range s.all {
		c.Close()
	}
	s.mu.Unlock()
	if sp, err := SocketPath(); err == nil {
		_ = os.Remove(sp)
	}
}
