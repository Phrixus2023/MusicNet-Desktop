package main

import "testing"

func TestUDPPortFromAddr(t *testing.T) {
	cases := map[string]int{":3478": 3478, "0.0.0.0:40000": 40000, "[::]:3478": 3478}
	for in, want := range cases {
		got, err := udpPortFromAddr(in)
		if err != nil || got != want {
			t.Fatalf("udpPortFromAddr(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	if _, err := udpPortFromAddr("3478"); err == nil {
		t.Fatal("expected invalid listen addr error")
	}
}

func TestSeedLocalDiscoveryURL(t *testing.T) {
	cases := map[string]string{
		":8787":          "http://127.0.0.1:8787",
		"0.0.0.0:8787":   "http://127.0.0.1:8787",
		"[::]:8787":      "http://127.0.0.1:8787",
		"127.0.0.1:9000": "http://127.0.0.1:9000",
	}
	for in, want := range cases {
		if got := seedLocalDiscoveryURL(in); got != want {
			t.Fatalf("seedLocalDiscoveryURL(%q) = %q, want %q", in, got, want)
		}
	}
}
