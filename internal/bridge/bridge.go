// Package bridge connects the sias daemon to the extension in the noise profile.
//
//	extension ⇄ (native messaging, stdin/stdout) ⇄ host process ⇄ (Unix socket) ⇄ daemon
//
// Brave starts the host process itself; it only passes messages through. If no daemon is
// running, the host exits at once and the extension stays idle.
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
	"sias/internal/identity"
	"sias/internal/state"
	"sync"
	"sync/atomic"
	"time"
)

// HostName: name of the native messaging host; extension.Render puts it into HOST in
// background.js.
func HostName() string { return identity.Current().HostName }

// ExtensionBuild must match BUILD in extension/background.js. If an older extension
// connects, sias reloads it.
const ExtensionBuild = 40

// ParkTitle is the window title of the extension's start page (park.html), the extension's
// name; the i3 rule moves windows with this title to the scratchpad at once.
func ParkTitle() string { return identity.Current().Name }

// ExtensionID follows from the installation's public key (identity, manifest "key").
func ExtensionID() string { return identity.Current().ExtensionID }

// SocketPath lives in the user's volatile runtime directory.
func SocketPath() (string, error) {
	d, err := state.RuntimeDir() // daemon and native messaging host determine the same name
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "bridge.sock"), nil
}

// ---------- host process (started by Brave) ----------

// RunHost passes messages between native messaging (stdin/stdout) and the daemon socket.
func RunHost(stdin io.Reader, stdout io.Writer) error {
	sp, err := SocketPath()
	if err != nil {
		return err
	}
	conn, err := net.DialTimeout("unix", sp, 2*time.Second)
	if err != nil {
		return nil // no daemon: exit quietly
	}
	defer conn.Close()

	errc := make(chan error, 2)
	go func() { // extension → daemon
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
	go func() { // daemon → extension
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

// Install writes the native messaging manifest for Brave.
func Install(braveDataDir, exe string) (string, error) {
	d := filepath.Join(braveDataDir, "NativeMessagingHosts")
	if err := os.MkdirAll(d, 0o755); err != nil {
		return "", err
	}
	m := map[string]any{
		"name":            HostName(),
		"description":     identity.Current().Description,
		"path":            exe,
		"type":            "stdio",
		"allowed_origins": []string{"chrome-extension://" + ExtensionID() + "/"},
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	p := filepath.Join(d, HostName()+".json")
	// Atomic: Brave reads the file at every start of the host.
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return p, err
	}
	return p, os.Rename(tmp, p)
}

// ---------- daemon side ----------

// Server accepts the connection of the host process and sends commands to the extension.
//
// Several noise profiles have the same extension, and each can connect (e.g. when the user
// opens another profile). Commands only go to the one connection WaitHello accepted; messages
// of other connections are dropped.
type Server struct {
	ln     net.Listener
	mu     sync.Mutex
	conn   net.Conn   // accepted connection
	lost   bool       // accepted connection lost (Brave exited or crashed)
	all    []net.Conn // all, for closing
	token  string     // profile token of the accepted extension
	seq    atomic.Int64
	wait   map[int64]chan map[string]any
	hello  chan Hello
	events chan map[string]any
	closed chan struct{}
}

// Hello is the sign-on of an extension: build, profile token (random, fixed per profile) and
// the start times of the park pages open in its profile.
type Hello struct {
	Build int
	Token string
	Parks []int64
	conn  net.Conn
}

// HasPark reports whether the park page with start time t is open in this extension's profile.
func (h Hello) HasPark(t int64) bool {
	for _, p := range h.Parks {
		if p == t {
			return true
		}
	}
	return false
}

// Listen opens the socket.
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

// ErrLost: the connection to the extension is lost; further commands are pointless.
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
			continue // other extension (other profile)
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

// dropped: when the accepted connection ends, all waiting commands get ErrLost at once.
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

// Events returns messages of the extension, e.g. {"event":"foreign"}.
func (s *Server) Events() <-chan map[string]any { return s.events }

// WaitHello waits for the sign-on of an extension that accept accepts (nil: any) and makes its
// connection the active one. Other sign-ons are skipped; their connection stays open until
// Close without getting commands.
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

// Token: profile token of the accepted extension.
func (s *Server) Token() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.token
}

// Call sends a command and waits for the answer.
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

// Close ends the connection. The extension then closes all its windows.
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
