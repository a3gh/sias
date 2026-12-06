package netwatch

import (
	"testing"
	"time"
)

func TestParseRoute(t *testing.T) {
	s := "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n" +
		"virbr2\t0002000A\t00000000\t0001\t0\t0\t0\t00FFFFFF\t0\t0\t0\n" +
		"wwan0\t00000000\t0101A8C0\t0003\t0\t0\t900\t00000000\t0\t0\t0\n" +
		"wlp2s0\t00000000\t01B2A8C0\t0003\t0\t0\t600\t00000000\t0\t0\t0\n"
	i, gw, err := parseRoute(s)
	if err != nil || i != "wlp2s0" || gw != "192.168.178.1" {
		t.Fatalf("%s %s %v", i, gw, err)
	}
}

func TestParseRx(t *testing.T) {
	s := " face |bytes\n  enp1s0:       0       0\nwlp2s0: 4357575307 2968620    0\n"
	if n, err := parseRx(s, "wlp2s0"); err != nil || n != 4357575307 {
		t.Fatal(n, err)
	}
}

func TestPingAndSlow(t *testing.T) {
	ms := parsePing("64 bytes from 192.168.178.1: icmp_seq=1 ttl=64 time=1.47 ms\n... time=30.2 ms\n... time=2.1 ms\n")
	if median(ms) != 2100*time.Microsecond {
		t.Fatal(ms)
	}
	if Slow(2*time.Millisecond, 20*time.Millisecond) || !Slow(2*time.Millisecond, 60*time.Millisecond) {
		t.Fatal("Schwelle")
	}
	var w *Watch
	if w.Err() != nil {
		t.Fatal("nil-Watch")
	}
}
