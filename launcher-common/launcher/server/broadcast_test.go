package server

import (
	"net"
	"net/netip"
	"slices"
	"testing"

	mapset "github.com/deckarep/golang-set/v3"
)

// targetsFor returns the targets of every source bound to sourceIP, spelled as
// net.UDPAddr does and sorted, so a test does not depend on map iteration order:
// the ports are a set, and the targets of one source follow its iteration.
func targetsFor(mapping map[*net.UDPAddr][]*net.UDPAddr, sourceIP string) (targets []string) {
	for source, sourceTargets := range mapping {
		if source.IP.String() != sourceIP {
			continue
		}
		targets = nil
		for _, target := range sourceTargets {
			targets = append(targets, target.String())
		}
	}
	slices.Sort(targets)
	return
}

// A server on the launcher's own machine is asked directly: the LAN interfaces
// only reach it when the OS loops broadcast/multicast back and the firewall lets
// the reply in, which is exactly what fails when the launcher started its own
// server but cannot find one that is already running.
func TestBuildTargetAddrsQueriesLoopbackDirectly(t *testing.T) {
	eth := &net.Interface{Name: "eth0", Flags: net.FlagUp | net.FlagBroadcast | net.FlagMulticast}
	loopback := &net.Interface{Name: "lo", Flags: net.FlagUp | net.FlagLoopback | net.FlagMulticast}
	interfaces := map[*net.Interface][]*net.IPNet{
		eth:      {{IP: net.IPv4(192, 168, 1, 10), Mask: net.CIDRMask(24, 32)}},
		loopback: {{IP: net.IPv4(127, 0, 0, 1), Mask: net.CIDRMask(8, 32)}},
	}
	groups := mapset.NewThreadUnsafeSet[netip.Addr](netip.MustParseAddr("239.31.97.8"))
	ports := mapset.NewThreadUnsafeSet[uint16](31978)

	mapping := buildTargetAddrs(interfaces, groups, ports)

	loopbackTargets := targetsFor(mapping, "127.0.0.1")
	if !slices.Equal(loopbackTargets, []string{"127.0.0.1:31978"}) {
		t.Fatalf("loopback targets = %v, want a single unicast query to 127.0.0.1:31978", loopbackTargets)
	}
	ethTargets := targetsFor(mapping, "192.168.1.10")
	if !slices.Contains(ethTargets, "192.168.1.255:31978") {
		t.Errorf("eth targets = %v, want the broadcast address", ethTargets)
	}
	if !slices.Contains(ethTargets, "239.31.97.8:31978") {
		t.Errorf("eth targets = %v, want the multicast group", ethTargets)
	}
	if slices.Contains(ethTargets, "127.0.0.1:31978") {
		t.Errorf("eth targets = %v, the loopback query must not be repeated on every interface", ethTargets)
	}
}

// The loopback interface is not always reported as up or with an IPv4 address;
// the local server still has to be asked.
func TestBuildTargetAddrsFallsBackToLoopback(t *testing.T) {
	eth := &net.Interface{Name: "eth0", Flags: net.FlagUp | net.FlagBroadcast}
	interfaces := map[*net.Interface][]*net.IPNet{
		eth: {{IP: net.IPv4(10, 0, 0, 5), Mask: net.CIDRMask(8, 32)}},
	}
	mapping := buildTargetAddrs(interfaces, mapset.NewThreadUnsafeSet[netip.Addr](), mapset.NewThreadUnsafeSet[uint16](31978))

	if targets := targetsFor(mapping, "127.0.0.1"); !slices.Equal(targets, []string{"127.0.0.1:31978"}) {
		t.Fatalf("loopback targets = %v, want a single unicast query even without a loopback interface", targets)
	}
}

// Multicast disabled is a configuration the troubleshooting guide recommends,
// and the local server must still be found.
func TestBuildTargetAddrsKeepsLoopbackWithoutMulticast(t *testing.T) {
	eth := &net.Interface{Name: "eth0", Flags: net.FlagUp | net.FlagBroadcast}
	interfaces := map[*net.Interface][]*net.IPNet{
		eth: {{IP: net.IPv4(10, 0, 0, 5), Mask: net.CIDRMask(8, 32)}},
	}
	mapping := buildTargetAddrs(interfaces, mapset.NewThreadUnsafeSet[netip.Addr](), mapset.NewThreadUnsafeSet[uint16](31978, 32000))

	if targets := targetsFor(mapping, "127.0.0.1"); !slices.Equal(targets, []string{"127.0.0.1:31978", "127.0.0.1:32000"}) {
		t.Fatalf("loopback targets = %v, want one unicast query per configured port", targets)
	}
}

// No port means no query at all, not a socket per interface that waits for
// answers nobody asked for.
func TestBuildTargetAddrsWithoutPortsIsEmpty(t *testing.T) {
	eth := &net.Interface{Name: "eth0", Flags: net.FlagUp | net.FlagBroadcast | net.FlagMulticast}
	interfaces := map[*net.Interface][]*net.IPNet{
		eth: {{IP: net.IPv4(10, 0, 0, 5), Mask: net.CIDRMask(8, 32)}},
	}
	mapping := buildTargetAddrs(interfaces, mapset.NewThreadUnsafeSet[netip.Addr](), mapset.NewThreadUnsafeSet[uint16]())
	if len(mapping) != 0 {
		t.Fatalf("mapping has %d sources, want none without ports", len(mapping))
	}
}

func TestCalculateBroadcastIPv4(t *testing.T) {
	tests := []struct {
		ip   string
		mask net.IPMask
		want string
	}{
		{"192.168.1.100", net.CIDRMask(24, 32), "192.168.1.255"},
		{"10.0.0.50", net.CIDRMask(8, 32), "10.255.255.255"},
		{"172.16.0.1", net.CIDRMask(16, 32), "172.16.255.255"},
		{"192.168.1.100", net.CIDRMask(17, 32), "192.168.127.255"},
		{"0.0.0.0", net.CIDRMask(0, 32), "255.255.255.255"},
		{"192.168.1.100", net.CIDRMask(32, 32), "192.168.1.100"},
	}
	for _, tt := range tests {
		ip := net.ParseIP(tt.ip).To4()
		got := calculateBroadcastIPv4(ip, tt.mask)
		if got.String() != tt.want {
			t.Errorf("calculateBroadcastIPv4(%s, %v) = %s, want %s", tt.ip, tt.mask, got, tt.want)
		}
	}
}
