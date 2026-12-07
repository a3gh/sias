package avoid

import (
	"testing"
	"time"
)

func TestAvoid(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 7, 18, 0, 0, 0, time.UTC)
	if err := Add(dir, "WWW.Reddit.com", now); err != nil {
		t.Fatal(err)
	}
	m, err := Load(dir, now.Add(time.Hour))
	if err != nil || !m["www.reddit.com"].After(now) {
		t.Fatalf("%v %v", m, err)
	}
	if m, _ := Load(dir, now.Add(For+time.Minute)); len(m) != 0 {
		t.Errorf("nicht abgelaufen: %v", m)
	}
}
