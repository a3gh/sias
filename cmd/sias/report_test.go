package main

import (
	"reflect"
	"testing"
)

func TestJSONFlag(t *testing.T) {
	for _, c := range []struct {
		in   []string
		on   bool
		rest []string
	}{
		{nil, false, []string{}},
		{[]string{"2h"}, false, []string{"2h"}},
		{[]string{"2h", "-json"}, true, []string{"2h"}},
		{[]string{"--json", "autonomous", "until", "18:00"}, true, []string{"autonomous", "until", "18:00"}},
	} {
		on, rest := jsonFlag(c.in)
		if on != c.on || !reflect.DeepEqual(rest, c.rest) {
			t.Errorf("%v → %v %v", c.in, on, rest)
		}
	}
}

func TestEnglishMode(t *testing.T) {
	for de, en := range map[string]string{"gemischt": "mixed", "autonom": "autonomous", "parallel": "parallel"} {
		if got := englishMode(de); got != en {
			t.Errorf("%s → %s", de, got)
		}
	}
}
