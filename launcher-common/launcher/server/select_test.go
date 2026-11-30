package server

import (
	"net"
	"testing"
	"time"

	"github.com/luskaner/ageServer/common"
	commonServer "github.com/luskaner/ageServer/common/server"
)

func measured(ip string, mode common.CertMode) MesuredIpAddress {
	data := &commonServer.AnnounceMessageDataSupportedLatest{GameTitle: "age2", Version: "2", Mode: string(mode)}
	return MesuredIpAddress{
		Ip:   net.ParseIP(ip),
		Mode: string(mode),
		Data: data,
	}
}

func TestSelectServerIPPrefersTheGameClass(t *testing.T) {
	addrs := []MesuredIpAddress{
		measured("192.168.1.10", common.CertModeModern),
		measured("192.168.1.17", common.CertModeLegacy),
	}
	selected, ok := SelectServerIP("age2", addrs, nil)
	if !ok || selected.Ip.String() != "192.168.1.17" {
		t.Fatalf("age2 selected %v, want the legacy address", selected.Ip)
	}
	selected, ok = SelectServerIP("age4", addrs, nil)
	if !ok || selected.Ip.String() != "192.168.1.10" {
		t.Fatalf("age4 selected %v, want the modern address", selected.Ip)
	}
}

// A server on this machine answers from every interface in the same
// millisecond. The address on the machine's own network is the one worth
// showing, and the tie is broken by address, not by map order: the row keeps one
// address and one set of hostnames instead of looking like another server on
// every pass.
func TestOrderMeasuredAddressesPrefersTheLocalNetwork(t *testing.T) {
	addrs := []MesuredIpAddress{
		{Ip: net.ParseIP("127.0.0.1"), Latency: time.Millisecond},
		{Ip: net.ParseIP("172.30.32.1"), Latency: time.Millisecond},
		{Ip: net.ParseIP("192.168.1.129"), Latency: 2 * time.Millisecond},
		{Ip: net.ParseIP("172.21.224.1"), Latency: time.Millisecond},
	}
	_, preferred, err := net.ParseCIDR("192.168.1.0/24")
	if err != nil {
		t.Fatal(err)
	}
	orderMeasuredAddresses(addrs, preferred)
	want := []string{"192.168.1.129", "172.21.224.1", "172.30.32.1", "127.0.0.1"}
	for i := range want {
		if addrs[i].Ip.String() != want[i] {
			t.Fatalf("order = %v, want %v", addresses(addrs), want)
		}
	}

	// Without a local network the latency decides, and the ties stay stable.
	orderMeasuredAddresses(addrs, nil)
	want = []string{"172.21.224.1", "172.30.32.1", "192.168.1.129", "127.0.0.1"}
	for i := range want {
		if addrs[i].Ip.String() != want[i] {
			t.Fatalf("order without a local network = %v, want %v", addresses(addrs), want)
		}
	}
}

func addresses(addrs []MesuredIpAddress) []string {
	ips := make([]string, len(addrs))
	for i, addr := range addrs {
		ips[i] = addr.Ip.String()
	}
	return ips
}

func TestSelectServerIPOldServerAndFallback(t *testing.T) {
	old := MesuredIpAddress{Ip: net.ParseIP("192.168.1.5"), Data: &commonServer.AnnounceMessageDataSupportedLatest{GameTitle: "age2", Version: "1"}}
	selected, ok := SelectServerIP("age2", []MesuredIpAddress{old}, func(string) {
		t.Fatal("an old server with no mode must be used without a warning")
	})
	if !ok || selected.Ip.String() != "192.168.1.5" {
		t.Fatalf("selected %v, want the old server", selected.Ip)
	}

	warned := false
	odd := MesuredIpAddress{Ip: net.ParseIP("192.168.1.10"), Data: &commonServer.AnnounceMessageDataSupportedLatest{GameTitle: "age2", Version: "3", Mode: "unknown"}}
	selected, ok = SelectServerIP("age2", []MesuredIpAddress{odd}, func(string) {
		warned = true
	})
	if !ok || !warned || selected.Ip.String() != "192.168.1.10" {
		t.Fatalf("expected a warned fallback, got %v warned=%v", selected.Ip, warned)
	}
	if _, ok = SelectServerIP("age2", nil, nil); ok {
		t.Fatal("no addresses must not resolve")
	}
}
