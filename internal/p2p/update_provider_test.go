package p2p

import (
	"net"
	"testing"

	"musicnet/internal/hostcore/yaomeeting"
)

func TestUpdatePeerPriorityPrefersLANAndSameWAN(t *testing.T) {
	lanNet := &net.IPNet{IP: net.IPv4(192, 168, 50, 0), Mask: net.CIDRMask(24, 32)}
	localWAN := net.ParseIP("49.113.150.61")
	s := &Service{
		peers: map[string]*peerState{
			"phone-lan": {card: &meeting.Card{NodeID: "phone-lan", Addrs: []string{"udp/192.168.50.23:41737", "udp/49.113.150.61:2273"}}},
			"phone-wan": {card: &meeting.Card{NodeID: "phone-wan", Addrs: []string{"udp/49.113.150.61:2273", "udp/127.0.0.1:41737"}}},
			"seed":      {card: &meeting.Card{NodeID: "seed", Addrs: []string{"udp/110.41.133.112:3478"}}},
		},
	}
	if got := s.updatePeerPriority("phone-lan", []*net.IPNet{lanNet}, localWAN); got != updatePeerPriorityLAN {
		t.Fatalf("LAN phone priority = %d, want %d", got, updatePeerPriorityLAN)
	}
	if got := s.updatePeerPriority("phone-wan", []*net.IPNet{lanNet}, localWAN); got != updatePeerPrioritySameWAN {
		t.Fatalf("same-WAN phone priority = %d, want %d", got, updatePeerPrioritySameWAN)
	}
	if got := s.updatePeerPriority("seed", []*net.IPNet{lanNet}, localWAN); got != updatePeerPriorityDirect {
		t.Fatalf("public seed priority = %d, want %d", got, updatePeerPriorityDirect)
	}
}

func TestUpdateProviderConcurrencyLimits(t *testing.T) {
	cases := []struct {
		priority int
		want     int
	}{
		{updatePeerPriorityLAN, 0},
		{updatePeerPrioritySameWAN, 4},
		{updatePeerPriorityDirect, 1},
		{updatePeerPriorityRelay, 1},
	}
	for _, c := range cases {
		p := &updateProvider{priority: c.priority}
		if got := p.maxConcurrent(); got != c.want {
			t.Errorf("priority %d maxConcurrent = %d, want %d", c.priority, got, c.want)
		}
	}
}
