package brave

import "testing"

func TestParseCmdline(t *testing.T) {
	cases := []struct {
		raw       string
		dir       string
		child, ok bool
	}{
		// Argumente NUL-getrennt
		{"/opt/brave.com/brave/brave\x00--profile-directory=Profile 9\x00--user-data-dir=/tmp/a b\x00about:blank\x00", "/tmp/a b", false, true},
		// von Chromium umgeschriebener Prozesstitel (ein String)
		{"/opt/brave.com/brave/brave --profile-directory=Profile 9 --user-data-dir=/tmp/x/bravetest --flag\x00", "/tmp/x/bravetest", false, true},
		{"/opt/brave.com/brave/brave --profile-directory=Profile 2 --user-data-dir=/tmp/x/brave test about:blank\x00", "/tmp/x/brave test", false, true},
		{"/opt/brave.com/brave/brave --type=renderer --user-data-dir=/tmp/x\x00", "/tmp/x", true, true},
		{"/opt/brave.com/brave/brave\x00", "", false, true},
		{"/bin/bash\x00/usr/bin/brave-browser\x00--user-data-dir=/tmp/x\x00", "", false, false},
	}
	for _, c := range cases {
		_, dir, child, ok := parseCmdline([]byte(c.raw))
		if ok != c.ok || (ok && (dir != c.dir || child != c.child)) {
			t.Errorf("%q: dir=%q child=%v ok=%v", c.raw, dir, child, ok)
		}
	}
}
