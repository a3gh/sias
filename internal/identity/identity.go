// Package identity holds what makes one installation recognisable from the outside
// (OPEN-SOURCE.md 1.2): the extension's public key (and with it its ID), its name, which is also
// the window title of its start page, its description and the name of the native messaging
// host. Open code would otherwise give every installation the same markers.
//
// The identity is generated, not chosen, and lives in identity.json in the state folder. Without
// that file the built-in Default applies – the values this program used before 14.12.2026, so
// an existing installation keeps its extension. No private key is created: an unpacked extension
// only needs the public "key" in its manifest.
package identity

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"sias/internal/state"
	"strings"
	"sync"
	"testing"
)

// Identity of one installation.
type Identity struct {
	Key         string `json:"key"`          // public key, base64 DER (SubjectPublicKeyInfo)
	ExtensionID string `json:"extension_id"` // follows from Key
	HostName    string `json:"host_name"`    // native messaging host
	Name        string `json:"name"`         // extension name and window title of park.html
	Description string `json:"description"`
}

// Default: the identity of installations from before 14.12.2026.
var Default = Identity{
	Key:         "MIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8AMIIBCgKCAQEAmUNwSWtGz1owXeMD02jnHJC47iCzjWavOpPfE668RUiJ/Je29bgOV5FijGCvQ2eYKY/kTyvz2GnuVAaDHenMPHiOcZEpK/hfDVe418TE3Fd8RCBKSnhXFK34QCpfm2JnkmmPfTgcqvbfGVFpJBRTzSWEyGBBWdsPXMeVw64S8ymBbo0kU8qiLISYJULma6vUoKd1qSJBhnPlHlyeP5kCdcmWfCDt3gPEP47wcT24Im8quVaD6wXWNug1725oUQmkixQKVZJiL/2Z0NPTNllGBr40rrmId/eIU1t8EuJ2K+meZt6+tb1KbTbsiNYvSBGCC2GZL+Txwtn99b0vhyWkNQIDAQAB",
	ExtensionID: "encejepfeoefekmmfcnpcaejjlhemdnb",
	HostName:    "local.reading.helper",
	Name:        "Reading Helper",
	Description: "Helper",
}

// IDFromKey computes the extension ID the way Chromium does: SHA-256 of the DER key, first 16
// bytes as hex, digits 0–f mapped to a–p.
func IDFromKey(key string) (string, error) {
	der, err := base64.StdEncoding.DecodeString(key)
	if err != nil {
		return "", fmt.Errorf("Schlüssel ist kein Base64: %w", err)
	}
	sum := sha256.Sum256(der)
	var b strings.Builder
	for _, c := range fmt.Sprintf("%x", sum[:16]) {
		v := c - '0'
		if c >= 'a' {
			v = c - 'a' + 10
		}
		b.WriteByte(byte('a' + v))
	}
	return b.String(), nil
}

var hostRe = regexp.MustCompile(`^[a-z0-9_]+(\.[a-z0-9_]+)*$`)

// Check reports the first problem of an identity.
func (id Identity) Check() error {
	want, err := IDFromKey(id.Key)
	if err != nil {
		return err
	}
	if _, err := x509.ParsePKIXPublicKey(mustDecode(id.Key)); err != nil {
		return fmt.Errorf("Schlüssel ist kein öffentlicher Schlüssel: %w", err)
	}
	if id.ExtensionID != want {
		return fmt.Errorf("Erweiterungs-ID %q passt nicht zum Schlüssel (%s)", id.ExtensionID, want)
	}
	if !hostRe.MatchString(id.HostName) {
		return fmt.Errorf("Host-Name %q: nur a–z, 0–9, _ und Punkte dazwischen", id.HostName)
	}
	if strings.TrimSpace(id.Name) == "" || len(id.Name) > 45 || strings.ContainsAny(id.Name, "<>&\"\\\n") {
		return fmt.Errorf("Name %q: 1–45 Zeichen, ohne < > & \" \\", id.Name)
	}
	if len(id.Description) > 132 || strings.ContainsAny(id.Description, "<>&\"\\\n") {
		return fmt.Errorf("Beschreibung %q: höchstens 132 Zeichen, ohne < > & \" \\", id.Description)
	}
	return nil
}

func mustDecode(s string) []byte { b, _ := base64.StdEncoding.DecodeString(s); return b }

// Generate creates a new identity: own key pair (the private half is thrown away), name,
// description and host name from pools of plausible values.
func Generate() (Identity, error) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return Identity{}, err
	}
	der, err := x509.MarshalPKIXPublicKey(&priv.PublicKey)
	if err != nil {
		return Identity{}, err
	}
	key := base64.StdEncoding.EncodeToString(der)
	ext, err := IDFromKey(key)
	if err != nil {
		return Identity{}, err
	}
	n := pick(names)
	id := Identity{
		Key:         key,
		ExtensionID: ext,
		Name:        n.name,
		Description: n.desc,
		HostName:    pick(hostPrefixes) + "." + n.host + randomPart(4) + "." + pick(hostSuffixes),
	}
	return id, id.Check()
}

// randomPart: n random characters a–z0–9, so that host names do not come from a small fixed list
// (nobody sees them, a list in the public repo would be a signature).
func randomPart(n int) string {
	const abc = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, n)
	for i := range b {
		b[i] = pick([]byte(abc))
	}
	return string(b)
}

func pick[T any](xs []T) T {
	i, err := rand.Int(rand.Reader, big.NewInt(int64(len(xs))))
	if err != nil {
		return xs[0]
	}
	return xs[i.Int64()]
}

// File returns the path of identity.json (state folder; not created here).
func File() (string, error) {
	base, err := state.StateBase()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, state.Name(), "identity.json"), nil
}

// Load reads the identity. No file = Default (and exists false).
func Load() (id Identity, exists bool, err error) {
	if testing.Testing() && os.Getenv("XDG_STATE_HOME") == "" {
		return Default, false, nil // tests never read the real state
	}
	f, err := File()
	if err != nil {
		return Default, false, err
	}
	b, err := os.ReadFile(f)
	if errors.Is(err, os.ErrNotExist) {
		return Default, false, nil
	}
	if err != nil {
		return Default, false, err
	}
	if err := json.Unmarshal(b, &id); err != nil {
		return Default, true, fmt.Errorf("%s defekt: %w", f, err)
	}
	if err := id.Check(); err != nil {
		return Default, true, fmt.Errorf("%s: %w", f, err)
	}
	return id, true, nil
}

// Save writes the identity. An existing file is never overwritten: changing the identity of an
// installation means a new extension in Brave (see OPEN-SOURCE.md 9.2, step 2).
func Save(id Identity) error {
	if err := id.Check(); err != nil {
		return err
	}
	f, err := File()
	if err != nil {
		return err
	}
	if _, err := os.Stat(f); err == nil {
		return fmt.Errorf("%s gibt es schon; eine Installation behält ihre Identität", f)
	}
	if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(id, "", "  ")
	if err != nil {
		return err
	}
	tmp := f + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, f)
}

var (
	once    sync.Once
	current Identity
)

// Current returns the identity of this installation, read once per process. A broken file
// falls back to Default; sias selftest reports it.
func Current() Identity {
	once.Do(func() { current, _, _ = Load() })
	return current
}
