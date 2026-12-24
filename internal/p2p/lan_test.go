package p2p

import (
	"net"
	"testing"
)

func TestClassifyCardEndpointsPrefersLAN(t *testing.T) {
	nets := []*net.IPNet{{IP: net.IPv4(192, 168, 1, 0), Mask: net.CIDRMask(24, 32)}}
	addrs := []string{
		"udp/8.8.8.8:1000",
		"udp/192.168.1.23:1000",
		"udp/10.0.0.5:1000",
		"udp/127.0.0.1:1000",
	}
	eps := classifyCardEndpointsWithNets(addrs, nets)
	want := []string{"192.168.1.23:1000", "8.8.8.8:1000", "10.0.0.5:1000"}
	if len(eps) != len(want) {
		t.Fatalf("got %d endpoints, want %d (loopback should be skipped)", len(eps), len(want))
	}
	for i, ep := range eps {
		if got := ep.addr.String(); got != want[i] {
			t.Fatalf("endpoint[%d] = %s, want %s", i, got, want[i])
		}
		if i == 0 && !ep.local {
			t.Fatalf("endpoint[%d] %s should be local", i, ep.addr)
		}
		if i > 0 && ep.local {
			t.Fatalf("endpoint[%d] %s should not be local", i, ep.addr)
		}
	}
}

func TestCardHasLocalEndpoint(t *testing.T) {
	nets := []*net.IPNet{{IP: net.IPv4(192, 168, 1, 0), Mask: net.CIDRMask(24, 32)}}
	if !cardHasLocalEndpointWithNets([]string{"udp/8.8.8.8:1000", "udp/192.168.1.9:1000"}, nets) {
		t.Fatal("same subnet endpoint should count as local")
	}
	if cardHasLocalEndpointWithNets([]string{"udp/8.8.8.8:1000", "udp/10.0.0.9:1000"}, nets) {
		t.Fatal("remote endpoint should not count as local")
	}
	if cardHasLocalEndpointWithNets([]string{"udp/127.0.0.1:1000"}, nets) {
		t.Fatal("loopback from peer card should not count as local")
	}
}
