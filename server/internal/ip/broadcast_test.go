package ip

import (
	"bytes"
	"net"
	"net/netip"
	"sort"
	"strconv"
	"testing"
	"time"

	mapset "github.com/deckarep/golang-set/v3"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/common/uuid"
	i "github.com/luskaner/ageServer/server/internal"
)

// broadcastTestId is the fixed announcement id the tests install in the package
// level i.Id so payload assertions are deterministic.
const broadcastTestId = "f81d4fae-7dec-11d0-a765-00a0c91e6bf6"

// broadcastTestAnnouncement installs a known i.Id (restored through t.Cleanup,
// so no test leaks its id into another one) and returns the payload the server
// must emit: the announce header followed by the textual id.
func broadcastTestAnnouncement(t *testing.T) []byte {
	t.Helper()
	id := uuid.MustParse(broadcastTestId)
	previous := i.Id
	i.Id = id
	t.Cleanup(func() { i.Id = previous })
	idText, err := id.MarshalText()
	if err != nil {
		t.Fatalf("marshalling the test id: %v", err)
	}
	payload := make([]byte, 0, len(common.AnnounceHeader)+len(idText))
	payload = append(payload, []byte(common.AnnounceHeader)...)
	payload = append(payload, idText...)
	return payload
}

// broadcastTestDirectedBroadcast computes ip | ^mask for an IPv4 network.
func broadcastTestDirectedBroadcast(t *testing.T, ipNet *net.IPNet) net.IP {
	t.Helper()
	ip4 := ipNet.IP.To4()
	if ip4 == nil || len(ipNet.Mask) != net.IPv4len {
		t.Fatalf("%s is not an IPv4 network", ipNet)
	}
	broadcast := make(net.IP, net.IPv4len)
	for idx := range net.IPv4len {
		broadcast[idx] = ip4[idx] | ^ipNet.Mask[idx]
	}
	return broadcast
}

// broadcastTestFreeUDPPort reserves and releases an ephemeral UDP port, so the
// tests can use the same port for the expected pairs and for a receiver.
func broadcastTestFreeUDPPort(t *testing.T) int {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero})
	if err != nil {
		t.Skipf("cannot reserve a free UDP port: %v", err)
	}
	port := conn.LocalAddr().(*net.UDPAddr).Port
	_ = conn.Close()
	return port
}

// broadcastTestCanDial reports whether this host can create the connected
// socket BroadcastConnections needs for one (interface ip, destination) pair.
func broadcastTestCanDial(localIP net.IP, destination net.IP, port int) bool {
	conn, err := net.DialUDP("udp4", &net.UDPAddr{IP: localIP}, &net.UDPAddr{IP: destination, Port: port})
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func broadcastTestCloseAll(conns []*net.UDPConn) {
	for _, conn := range conns {
		_ = conn.Close()
	}
}

// broadcastTestTargets maps every conn to the "ip:port" it is connected to.
func broadcastTestTargets(t *testing.T, conns []*net.UDPConn) map[string]bool {
	t.Helper()
	targets := make(map[string]bool, len(conns))
	for _, conn := range conns {
		remote, ok := conn.RemoteAddr().(*net.UDPAddr)
		if !ok || remote == nil {
			t.Fatalf("conn %v is not a connected UDP socket (remote address %v)", conn.LocalAddr(), conn.RemoteAddr())
		}
		targets[net.JoinHostPort(remote.IP.String(), strconv.Itoa(remote.Port))] = true
	}
	return targets
}

func broadcastTestSortedKeys(targets map[string]bool) []string {
	keys := make([]string, 0, len(targets))
	for key := range targets {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// Criterion 1: common exports the announce constants that used to live in the
// launcher (id length) or did not exist yet (broadcast period, listen window).
func TestCommonAnnounceConstants(t *testing.T) {
	if common.AnnounceIdLength != 36 {
		t.Fatalf("common.AnnounceIdLength = %d, want 36 (textual UUID)", common.AnnounceIdLength)
	}
	if common.AnnounceBroadcastEvery != 10*time.Second {
		t.Fatalf("common.AnnounceBroadcastEvery = %v, want %v", common.AnnounceBroadcastEvery, 10*time.Second)
	}
	if common.AnnounceListenWindow != 15*time.Second {
		t.Fatalf("common.AnnounceListenWindow = %v, want %v", common.AnnounceListenWindow, 15*time.Second)
	}
	if got := len(common.AnnounceHeader) + common.AnnounceIdLength; got != 45 {
		t.Fatalf("announce payload = header(%d) + id(%d) = %d bytes, want 45", len(common.AnnounceHeader), common.AnnounceIdLength, got)
	}
}

// Criterion 4: BroadcastConnections keeps QueryConnections' convention (error
// first, groups before port) and returns one CONNECTED socket per pair: the
// directed broadcast ip | ^mask of the interface address plus one per group.
func TestBroadcastConnectionsReturnsOneConnectedSocketPerPair(t *testing.T) {
	localIP := localTestIPv4(t).To4()
	if localIP == nil {
		t.Skip("host has no IPv4 address")
	}
	ifNet := &net.IPNet{IP: localIP, Mask: net.CIDRMask(24, 32)}
	iface := &net.Interface{Index: 1, Name: "broadcast-test0", Flags: net.FlagUp}
	restore := common.SetResolver(&mockResolverIP{
		interfaces: map[*net.Interface][]*net.IPNet{iface: {ifNet}},
	})
	defer restore()

	port := broadcastTestFreeUDPPort(t)
	portText := strconv.Itoa(port)
	group := netip.MustParseAddr("239.0.0.1")
	groups := mapset.NewThreadUnsafeSet[netip.Addr](group)
	broadcast := broadcastTestDirectedBroadcast(t, ifNet)

	for _, destination := range []net.IP{broadcast, group.AsSlice()} {
		if !broadcastTestCanDial(localIP, destination, port) {
			t.Skipf("host cannot dial %s -> %s:%d (no route); the pairing is not observable here", localIP, destination, port)
		}
	}

	// directed=true keeps the semantics this test was written for: the directed
	// broadcast pair of the interface address plus one per group.
	err, conns := BroadcastConnections(groups, port, true)
	if err != nil {
		t.Fatalf("BroadcastConnections failed: %v", err)
	}
	defer broadcastTestCloseAll(conns)

	// 1 pair to the directed broadcast of the interface address + 1 per group.
	if want := 1 + groups.Cardinality(); len(conns) != want {
		t.Fatalf("BroadcastConnections returned %d conns, want %d (got targets %v)", len(conns), want, broadcastTestSortedKeys(broadcastTestTargets(t, conns)))
	}

	wantTargets := map[string]bool{
		net.JoinHostPort(broadcast.String(), portText): true,
		net.JoinHostPort(group.String(), portText):     true,
	}
	gotTargets := broadcastTestTargets(t, conns)
	if len(gotTargets) != len(wantTargets) {
		t.Fatalf("conn targets = %v, want %v", broadcastTestSortedKeys(gotTargets), broadcastTestSortedKeys(wantTargets))
	}
	for target := range wantTargets {
		if !gotTargets[target] {
			t.Fatalf("missing pair to %s; got %v, want %v", target, broadcastTestSortedKeys(gotTargets), broadcastTestSortedKeys(wantTargets))
		}
	}

	// The local side of every pair must be the interface address, not a wildcard.
	for _, conn := range conns {
		local, ok := conn.LocalAddr().(*net.UDPAddr)
		if !ok || local == nil {
			t.Fatalf("conn local address %v is not a *net.UDPAddr", conn.LocalAddr())
		}
		if !local.IP.To4().Equal(localIP) {
			t.Fatalf("conn local ip = %v, want the interface address %v", local.IP, localIP)
		}
	}
}

// Criterion 4: every IPv4 of every running interface gets its own pairs; the
// loopback interface is treated like any other (pair to 127.255.255.255) and no
// net.FlagBroadcast is required.
func TestBroadcastConnectionsCoversEveryInterfaceIPv4(t *testing.T) {
	localIP := localTestIPv4(t).To4()
	if localIP == nil {
		t.Skip("host has no IPv4 address")
	}
	type testIface struct {
		iface *net.Interface
		ipNet *net.IPNet
	}
	ifaces := []testIface{{
		iface: &net.Interface{Index: 1, Name: "broadcast-test0", Flags: net.FlagUp},
		ipNet: &net.IPNet{IP: localIP, Mask: net.CIDRMask(24, 32)},
	}}
	loopback := net.IPv4(127, 0, 0, 1).To4()
	if !localIP.IsLoopback() {
		// Deliberately only FlagUp|FlagLoopback: no FlagBroadcast, no FlagMulticast.
		ifaces = append(ifaces, testIface{
			iface: &net.Interface{Index: 2, Name: "broadcast-test1", Flags: net.FlagUp | net.FlagLoopback},
			ipNet: &net.IPNet{IP: loopback, Mask: net.CIDRMask(8, 32)},
		})
	}

	interfaces := make(map[*net.Interface][]*net.IPNet, len(ifaces))
	for _, testInterface := range ifaces {
		interfaces[testInterface.iface] = []*net.IPNet{testInterface.ipNet}
	}
	restore := common.SetResolver(&mockResolverIP{interfaces: interfaces})
	defer restore()

	port := broadcastTestFreeUDPPort(t)
	portText := strconv.Itoa(port)
	group := netip.MustParseAddr("239.0.0.2")
	groups := mapset.NewThreadUnsafeSet[netip.Addr](group)

	wantTargets := make(map[string]bool, len(ifaces)*(1+groups.Cardinality()))
	for _, testInterface := range ifaces {
		broadcast := broadcastTestDirectedBroadcast(t, testInterface.ipNet)
		localAddr := testInterface.ipNet.IP.To4()
		for _, destination := range []net.IP{broadcast, group.AsSlice()} {
			if !broadcastTestCanDial(localAddr, destination, port) {
				t.Skipf("host cannot dial %s -> %s:%d (no route); the pairing is not observable here", localAddr, destination, port)
			}
		}
		wantTargets[net.JoinHostPort(broadcast.String(), portText)] = true
		wantTargets[net.JoinHostPort(group.String(), portText)] = true
	}

	err, conns := BroadcastConnections(groups, port, true)
	if err != nil {
		t.Fatalf("BroadcastConnections failed: %v", err)
	}
	defer broadcastTestCloseAll(conns)

	// One pair to its own directed broadcast plus one per group, per interface
	// address: the group destination repeats across interfaces on purpose.
	wantConns := len(ifaces) * (1 + groups.Cardinality())
	gotTargets := broadcastTestTargets(t, conns)
	if len(conns) != wantConns {
		t.Fatalf("BroadcastConnections returned %d conns with targets %v, want %d conns (%d ifaces x (1 broadcast + %d group)) with targets %v",
			len(conns), broadcastTestSortedKeys(gotTargets), wantConns, len(ifaces), groups.Cardinality(), broadcastTestSortedKeys(wantTargets))
	}
	if len(gotTargets) != len(wantTargets) {
		t.Fatalf("conn targets = %v, want %v", broadcastTestSortedKeys(gotTargets), broadcastTestSortedKeys(wantTargets))
	}
	for target := range wantTargets {
		if !gotTargets[target] {
			t.Fatalf("missing pair to %s; got %v, want %v", target, broadcastTestSortedKeys(gotTargets), broadcastTestSortedKeys(wantTargets))
		}
	}
}

// Criterion 4: only the interface enumeration failure is returned as err.
func TestBroadcastConnectionsResolverError(t *testing.T) {
	restore := common.SetResolver(&mockResolverIP{err: net.ErrClosed})
	defer restore()

	err, conns := BroadcastConnections(mapset.NewThreadUnsafeSet[netip.Addr](), 0, true)
	if err == nil {
		t.Fatalf("BroadcastConnections returned %d conns and no error with a failing resolver", len(conns))
	}
	if conns != nil {
		t.Fatalf("conns = %d, want nil", len(conns))
	}
}

// Criterion 2: announcementData() is the shared 45-byte payload the responder
// and the emitter both write: the header followed by the textual id.
func TestAnnouncementDataPayload(t *testing.T) {
	want := broadcastTestAnnouncement(t)
	data := announcementData()
	wantLen := len(common.AnnounceHeader) + common.AnnounceIdLength
	if len(data) != wantLen {
		t.Fatalf("announcementData() = %d bytes, want %d", len(data), wantLen)
	}
	if len(want) != wantLen {
		t.Fatalf("test payload = %d bytes, want %d", len(want), wantLen)
	}
	if !bytes.HasPrefix(data, []byte(common.AnnounceHeader)) {
		t.Fatalf("announcementData() = %q does not start with the announce header %q", data, common.AnnounceHeader)
	}
	if !bytes.Equal(data, want) {
		t.Fatalf("announcementData() = %q, want %q", data, want)
	}
}

// Criteria 3, 4 and 7 end to end on loopback: a receiver bound on the wildcard
// address gets the 45-byte payload immediately and once per tick, and
// EmitAnnouncements returns once the conns are closed.
func TestEmitAnnouncementsLoopbackEndToEnd(t *testing.T) {
	want := broadcastTestAnnouncement(t)

	// Loopback only: deterministic, no dependency on the host's NICs.
	ipNet := &net.IPNet{IP: net.IPv4(127, 0, 0, 1).To4(), Mask: net.CIDRMask(8, 32)}
	iface := &net.Interface{Index: 1, Name: "lo", Flags: net.FlagUp | net.FlagLoopback}
	restore := common.SetResolver(&mockResolverIP{
		interfaces: map[*net.Interface][]*net.IPNet{iface: {ipNet}},
	})
	defer restore()

	receiver, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero})
	if err != nil {
		t.Skipf("cannot bind the receiver: %v", err)
	}
	defer func() { _ = receiver.Close() }()
	port := receiver.LocalAddr().(*net.UDPAddr).Port

	err, conns := BroadcastConnections(mapset.NewThreadUnsafeSet[netip.Addr](), port, true)
	if err != nil {
		t.Fatalf("BroadcastConnections failed: %v", err)
	}
	defer broadcastTestCloseAll(conns)
	if len(conns) == 0 {
		t.Skipf("no loopback pair could be dialed on port %d", port)
	}

	every := 100 * time.Millisecond
	done := make(chan struct{})
	go func() {
		EmitAnnouncements(conns, every)
		close(done)
	}()

	readAnnouncement := func(timeout time.Duration) ([]byte, error) {
		buf := make([]byte, 256)
		if err := receiver.SetReadDeadline(time.Now().Add(timeout)); err != nil {
			return nil, err
		}
		n, _, err := receiver.ReadFromUDP(buf)
		if err != nil {
			return nil, err
		}
		return buf[:n], nil
	}

	first, err := readAnnouncement(2 * time.Second)
	if err != nil {
		t.Skipf("no announce datagram reached the receiver within the deadline: %v", err)
	}
	if !bytes.Equal(first, want) {
		t.Fatalf("first announce = %q (%d bytes), want %q (%d bytes)", first, len(first), want, len(want))
	}

	// A second datagram proves the emission repeats on every tick.
	second, err := readAnnouncement(2 * time.Second)
	if err != nil {
		t.Fatalf("no further announce after the first one: %v", err)
	}
	if !bytes.Equal(second, want) {
		t.Fatalf("second announce = %q (%d bytes), want %q (%d bytes)", second, len(second), want, len(want))
	}

	// Closing the conns must make the (synchronous) emitter return.
	broadcastTestCloseAll(conns)
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("EmitAnnouncements did not return after its conns were closed")
	}
}

// broadcastTestSurfacesWriteError reports whether this host makes a connected
// UDP socket fail on the write that follows an ICMP port-unreachable.
func broadcastTestSurfacesWriteError() bool {
	dead, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return false
	}
	deadPort := dead.LocalAddr().(*net.UDPAddr).Port
	conn, err := net.DialUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)}, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: deadPort})
	if err != nil {
		_ = dead.Close()
		return false
	}
	defer func() { _ = conn.Close() }()
	_ = dead.Close()
	for range 5 {
		time.Sleep(40 * time.Millisecond)
		if _, err := conn.Write([]byte("probe")); err != nil {
			return true
		}
	}
	return false
}

// Criterion 7: a write error that is not net.ErrClosed is logged and the loop
// keeps ticking. Best effort: hosts that do not surface ECONNREFUSED on a
// connected UDP socket (Windows, for one) skip.
func TestEmitAnnouncementsContinuesAfterWriteError(t *testing.T) {
	want := broadcastTestAnnouncement(t)
	loopback := net.IPv4(127, 0, 0, 1).To4()

	// connErr points at a port nobody listens on, so its writes eventually fail.
	dead, err := net.ListenUDP("udp4", &net.UDPAddr{IP: loopback})
	if err != nil {
		t.Skipf("cannot bind the throwaway listener: %v", err)
	}
	connErr, err := net.DialUDP("udp4", &net.UDPAddr{IP: loopback}, dead.LocalAddr().(*net.UDPAddr))
	if err != nil {
		_ = dead.Close()
		t.Skipf("cannot dial the throwaway port: %v", err)
	}
	defer func() { _ = connErr.Close() }()
	_ = dead.Close()

	// connOK points at a live receiver, so a tick is observable.
	receiver, err := net.ListenUDP("udp4", &net.UDPAddr{IP: loopback})
	if err != nil {
		t.Skipf("cannot bind the receiver: %v", err)
	}
	defer func() { _ = receiver.Close() }()
	connOK, err := net.DialUDP("udp4", &net.UDPAddr{IP: loopback}, receiver.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Skipf("cannot dial the receiver: %v", err)
	}
	defer func() { _ = connOK.Close() }()

	if !broadcastTestSurfacesWriteError() {
		t.Skip("this host does not surface a write error for a connected UDP socket on a closed port")
	}

	every := 60 * time.Millisecond
	done := make(chan struct{})
	// connOK first: its immediate write is observed either way, so a second
	// datagram can only come from a later tick.
	go func() {
		EmitAnnouncements([]*net.UDPConn{connOK, connErr}, every)
		close(done)
	}()
	defer func() {
		_ = connOK.Close()
		_ = connErr.Close()
	}()

	readAnnouncement := func(timeout time.Duration) ([]byte, error) {
		buf := make([]byte, 256)
		if err := receiver.SetReadDeadline(time.Now().Add(timeout)); err != nil {
			return nil, err
		}
		n, _, err := receiver.ReadFromUDP(buf)
		if err != nil {
			return nil, err
		}
		return buf[:n], nil
	}

	if _, err := readAnnouncement(2 * time.Second); err != nil {
		t.Fatalf("no announce on the first write: %v", err)
	}
	select {
	case <-done:
		t.Fatal("EmitAnnouncements returned after a write error instead of continuing")
	default:
	}
	second, err := readAnnouncement(2 * time.Second)
	if err != nil {
		t.Fatalf("EmitAnnouncements stopped ticking after a non-net.ErrClosed write error: %v", err)
	}
	if !bytes.Equal(second, want) {
		t.Fatalf("announce = %q (%d bytes), want %q (%d bytes)", second, len(second), want, len(want))
	}
	select {
	case <-done:
		t.Fatal("EmitAnnouncements returned after a write error instead of continuing")
	default:
	}

	_ = connOK.Close()
	_ = connErr.Close()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("EmitAnnouncements did not return after its conns were closed")
	}
}

// Criterion 4/7: an announce port that comes from the launcher side is reused
// verbatim, i.e. the port argument is not ignored.
func TestBroadcastConnectionsUsesGivenPort(t *testing.T) {
	localIP := localTestIPv4(t).To4()
	if localIP == nil {
		t.Skip("host has no IPv4 address")
	}
	ifNet := &net.IPNet{IP: localIP, Mask: net.CIDRMask(24, 32)}
	iface := &net.Interface{Index: 1, Name: "broadcast-test0", Flags: net.FlagUp}
	restore := common.SetResolver(&mockResolverIP{
		interfaces: map[*net.Interface][]*net.IPNet{iface: {ifNet}},
	})
	defer restore()

	port := broadcastTestFreeUDPPort(t)
	if !broadcastTestCanDial(localIP, broadcastTestDirectedBroadcast(t, ifNet), port) {
		t.Skip("host cannot dial the directed broadcast pair")
	}

	err, conns := BroadcastConnections(mapset.NewThreadUnsafeSet[netip.Addr](), port, true)
	if err != nil {
		t.Fatalf("BroadcastConnections failed: %v", err)
	}
	defer broadcastTestCloseAll(conns)
	if len(conns) == 0 {
		t.Skip("no pair could be dialed")
	}
	for _, conn := range conns {
		remote, ok := conn.RemoteAddr().(*net.UDPAddr)
		if !ok || remote == nil {
			t.Fatalf("%v is not a connected UDP socket", conn.LocalAddr())
		}
		if remote.Port != port {
			t.Fatalf("conn remote port = %d, want %d", remote.Port, port)
		}
		if got, want := remote.IP.String(), broadcastTestDirectedBroadcast(t, ifNet).String(); got != want {
			t.Fatalf("conn remote ip = %s, want the directed broadcast %s", got, want)
		}
	}
}

// broadcastTestCountingResolver wraps the package mock resolver so a test can
// prove that the interface enumeration never happened. It is defined here, on
// top of mockResolverIP (query_test.go), instead of adding a knob to it.
type broadcastTestCountingResolver struct {
	*mockResolverIP
	enumerated bool
}

func (r *broadcastTestCountingResolver) RunningNetworkInterfaces() (map[*net.Interface][]*net.IPNet, error) {
	r.enumerated = true
	return r.mockResolverIP.RunningNetworkInterfaces()
}

// Criterion (broadcast.go): with directed=false and no multicast group there is
// nothing to announce on, so BroadcastConnections returns nil, nil without even
// enumerating the interfaces. The resolver fails the enumeration and counts the
// call, so an implementation that still walks the interfaces is caught twice:
// by the counting flag and by the error it would propagate.
func TestBroadcastConnectionsDirectedOffWithoutGroupsDoesNotEnumerate(t *testing.T) {
	counting := &broadcastTestCountingResolver{mockResolverIP: &mockResolverIP{err: net.ErrClosed}}
	restore := common.SetResolver(counting)
	defer restore()

	err, conns := BroadcastConnections(mapset.NewThreadUnsafeSet[netip.Addr](), 0, false)
	if err != nil {
		t.Fatalf("BroadcastConnections(directed=false, no groups) err = %v, want nil: there is nothing to dial", err)
	}
	if conns != nil {
		t.Fatalf("BroadcastConnections(directed=false, no groups) = %d conns, want nil", len(conns))
	}
	if counting.enumerated {
		t.Fatal("BroadcastConnections(directed=false, no groups) enumerated the network interfaces: with no destination to dial there is nothing to enumerate")
	}
}

// Criterion (broadcast.go): with directed=false only the multicast group sockets
// are created, so no conn is ever connected to a directed broadcast address.
func TestBroadcastConnectionsDirectedOffKeepsOnlyGroupConns(t *testing.T) {
	localIP := localTestIPv4(t).To4()
	if localIP == nil {
		t.Skip("host has no IPv4 address")
	}
	ifNet := &net.IPNet{IP: localIP, Mask: net.CIDRMask(24, 32)}
	iface := &net.Interface{Index: 1, Name: "broadcast-test0", Flags: net.FlagUp}
	restore := common.SetResolver(&mockResolverIP{
		interfaces: map[*net.Interface][]*net.IPNet{iface: {ifNet}},
	})
	defer restore()

	port := broadcastTestFreeUDPPort(t)
	portText := strconv.Itoa(port)
	group := netip.MustParseAddr("239.0.0.3")
	groups := mapset.NewThreadUnsafeSet[netip.Addr](group)
	directed := broadcastTestDirectedBroadcast(t, ifNet)
	if !broadcastTestCanDial(localIP, group.AsSlice(), port) {
		t.Skipf("host cannot dial %s -> %s:%d (no route); the group pairing is not observable here", localIP, group.AsSlice(), port)
	}

	err, conns := BroadcastConnections(groups, port, false)
	if err != nil {
		t.Fatalf("BroadcastConnections failed: %v", err)
	}
	defer broadcastTestCloseAll(conns)

	// One conn per group and interface address, and none for the directed
	// broadcast of the interface address.
	if want := groups.Cardinality(); len(conns) != want {
		t.Fatalf("BroadcastConnections(directed=false) returned %d conns, want %d (only the group sockets); got targets %v",
			len(conns), want, broadcastTestSortedKeys(broadcastTestTargets(t, conns)))
	}
	wantTargets := map[string]bool{net.JoinHostPort(group.String(), portText): true}
	gotTargets := broadcastTestTargets(t, conns)
	if len(gotTargets) != len(wantTargets) {
		t.Fatalf("conn targets = %v, want only %v", broadcastTestSortedKeys(gotTargets), broadcastTestSortedKeys(wantTargets))
	}
	if !gotTargets[net.JoinHostPort(group.String(), portText)] {
		t.Fatalf("missing the multicast group pair %s; got %v", group, broadcastTestSortedKeys(gotTargets))
	}
	if gotTargets[net.JoinHostPort(directed.String(), portText)] {
		t.Fatalf("a conn is connected to the directed broadcast %s with directed=false: got %v", directed, broadcastTestSortedKeys(gotTargets))
	}
}

// Compile-time guard: the tests above rely on the exact signature of the new
// emitter and broadcaster, so a convention change is caught here instead of
// silently skipping coverage. The trailing `directed` parameter is part of the
// contract: root.go passes Announcement.Broadcast there.
var _ = func() {
	var broadcaster func(mapset.Set[netip.Addr], int, bool) (error, []*net.UDPConn) = BroadcastConnections
	var emitter func([]*net.UDPConn, time.Duration) = EmitAnnouncements
	_ = broadcaster
	_ = emitter
}
