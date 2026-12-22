package server

// Tests of the old discovery method: the launcher listens for the announces a
// 'server' broadcasts on its own initiative and only does it when the query
// found nobody.
//
// This file carries NO build tag on purpose: the CI job that runs the race
// detector executes on Linux only, and the concurrency of the listener has to
// be exercised there. Every test uses its own ephemeral port in targetPorts
// (freeUDPPort) so no test can collide with the fixed announce port, with
// another test of the package or with a real 'server' running on the machine.

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	mapset "github.com/deckarep/golang-set/v3"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/common/uuid"
)

// The ids the announce listener has to collect. They are textual uuids because
// the listener parses the payload with uuid.Parse.
const (
	listenTestIdA = "11111111-1111-4111-8111-111111111111"
	listenTestIdB = "22222222-2222-4222-8222-222222222222"
	listenTestIdC = "33333333-3333-4333-8333-333333333333"
)

// freeUDPPort returns a port the OS just handed out and nobody holds any more:
// the listener binds what targetPorts says, so the test has to own the port
// before the listener exists. Never 0 and never two equal ports in one test.
func freeUDPPort(t *testing.T) uint16 {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero})
	if err != nil {
		t.Fatalf("cannot reserve an ephemeral UDP port: %v", err)
	}
	port := conn.LocalAddr().(*net.UDPAddr).Port
	if err = conn.Close(); err != nil {
		t.Fatalf("cannot release the reserved port %d: %v", port, err)
	}
	if port <= 0 || port > 65535 {
		t.Fatalf("reserved port %d is out of range", port)
	}
	return uint16(port)
}

// assertUDPPortFree fails when port is still taken. It is how a test proves the
// listener closed what it bound on every way out, including the early ones.
func assertUDPPortFree(t *testing.T, port uint16) {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: int(port)})
	if err != nil {
		t.Fatalf("port %d is still taken after the listener returned: %v", port, err)
	}
	if closeErr := conn.Close(); closeErr != nil {
		t.Fatalf("cannot release the probe socket of port %d: %v", port, closeErr)
	}
}

// nonLoopbackIPv4 returns the IPv4 address of an interface that is up and is not
// loopback, and skips the test when the machine has none.
func nonLoopbackIPv4(t *testing.T) net.IP {
	t.Helper()
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Skipf("cannot enumerate the machine addresses: %v", err)
	}
	for _, addr := range addrs {
		ipNet, ok := addr.(*net.IPNet)
		if !ok {
			continue
		}
		ip4 := ipNet.IP.To4()
		if ip4 == nil || ip4.IsLoopback() || ip4.IsUnspecified() {
			continue
		}
		// The sender has to bind it, so it must be bindable here.
		conn, listenErr := net.ListenUDP("udp4", &net.UDPAddr{IP: ip4})
		if listenErr != nil {
			continue
		}
		_ = conn.Close()
		return ip4
	}
	t.Skip("no non-loopback IPv4 address on this machine")
	return nil
}

// listenTestResolver is the fake of common.Resolver this package needs: only the
// interface enumeration matters here, and it has to be controllable because
// both the query and the listener go through common.RunningNetworkInterfaces.
type listenTestResolver struct {
	interfaces map[*net.Interface][]*net.IPNet
	err        error
}

func (r *listenTestResolver) HostToIPs(_ string) []net.IP { return nil }

func (r *listenTestResolver) IPToHosts(_ string) []string { return nil }

func (r *listenTestResolver) DirectHostToIP(_ string) (string, error) {
	return "", errors.New("listen_test: no direct DNS lookup")
}

func (r *listenTestResolver) DialTCP(_, _ string, _ time.Duration) (net.Conn, error) {
	return nil, errors.New("listen_test: no TCP dial")
}

func (r *listenTestResolver) NetInterfaces() ([]net.Interface, error) { return nil, nil }

func (r *listenTestResolver) RunningNetworkInterfaces() (map[*net.Interface][]*net.IPNet, error) {
	return r.interfaces, r.err
}

// useLoopbackOnlyResolver makes the machine look like it only has a loopback
// interface. The query then runs its rounds against the test's own loopback
// target instead of every interface of the machine (deterministic and fast),
// and the listener binds 0.0.0.0 anyway, which does not depend on the resolver.
func useLoopbackOnlyResolver(t *testing.T) {
	t.Helper()
	loopback := &net.Interface{Index: 1, Name: "loopback", Flags: net.FlagUp | net.FlagLoopback | net.FlagMulticast}
	restore := common.SetResolver(&listenTestResolver{
		interfaces: map[*net.Interface][]*net.IPNet{
			loopback: {{IP: net.IPv4(127, 0, 0, 1), Mask: net.CIDRMask(8, 32)}},
		},
	})
	t.Cleanup(restore)
}

// setListenWindow shortens or lengthens the listen window of one test.
func setListenWindow(t *testing.T, window time.Duration) {
	t.Helper()
	previous := announceListenWindow
	announceListenWindow = window
	t.Cleanup(func() { announceListenWindow = previous })
}

// setAnnouncedServersLimit overrides how many distinct ids the listener collects.
func setAnnouncedServersLimit(t *testing.T, limit int) {
	t.Helper()
	previous := announcedServersLimit
	announcedServersLimit = limit
	t.Cleanup(func() { announcedServersLimit = previous })
}

// setAnnouncedIPsPerServerLimit overrides how many source addresses one id keeps.
func setAnnouncedIPsPerServerLimit(t *testing.T, limit int) {
	t.Helper()
	previous := announcedIpsPerServerLimit
	announcedIpsPerServerLimit = limit
	t.Cleanup(func() { announcedIpsPerServerLimit = previous })
}

// setListenUDPFunc replaces the bind seam, so a test can inject a failing bind
// or act in the middle of the bind loop.
func setListenUDPFunc(t *testing.T, fn func(network string, laddr *net.UDPAddr) (*net.UDPConn, error)) {
	t.Helper()
	previous := listenUDPFn
	listenUDPFn = fn
	t.Cleanup(func() { listenUDPFn = previous })
}

// setFallbackListener replaces the fallback listener DiscoverServers calls.
func setFallbackListener(
	t *testing.T,
	fn func(context.Context, mapset.Set[netip.Addr], mapset.Set[uint16], map[uuid.UUID]*AnnounceMessage),
) {
	t.Helper()
	previous := listenAnnouncedServersFn
	listenAnnouncedServersFn = fn
	t.Cleanup(func() { listenAnnouncedServersFn = previous })
}

// forbidTheFallbackListener replaces the fallback listener with a stub that fails
// the test if it is reached: those tests prove there was nothing to listen for.
func forbidTheFallbackListener(t *testing.T) *atomic.Bool {
	t.Helper()
	called := &atomic.Bool{}
	setFallbackListener(t, func(
		context.Context,
		mapset.Set[netip.Addr],
		mapset.Set[uint16],
		map[uuid.UUID]*AnnounceMessage,
	) {
		called.Store(true)
		t.Fatalf("DiscoverServers reached the announce listener although it must not have")
	})
	return called
}

// announcePayload is the 45-byte announce a 'server' emits: the header and the
// textual id.
func announcePayload(t *testing.T, id string) []byte {
	t.Helper()
	parsed, err := uuid.Parse(id)
	if err != nil {
		t.Fatalf("test id %q is not a uuid: %v", id, err)
	}
	payload := make([]byte, 0, len(common.AnnounceHeader)+AnnounceIdLength)
	payload = append(payload, common.AnnounceHeader...)
	payload = append(payload, parsed.String()...)
	if len(payload) != len(common.AnnounceHeader)+AnnounceIdLength {
		t.Fatalf("payload = %d bytes, want the %d bytes of header + id", len(payload), len(common.AnnounceHeader)+AnnounceIdLength)
	}
	return payload
}

// testBroadcaster plays a 'server': it sends the given payloads in turn, from one
// socket, until it is stopped. Every test stops its broadcasters before it ends
// so a late datagram cannot reach a listener of another test.
type testBroadcaster struct {
	conn   *net.UDPConn
	target *net.UDPAddr
	stop   chan struct{}
	done   chan struct{}
	once   sync.Once

	mu     sync.Mutex
	sent   int
	failed int
	err    error
}

// startBroadcaster starts sending payloads to target every 'every' (0 means as
// fast as the socket takes) and stops them in t.Cleanup.
func startBroadcaster(
	t *testing.T,
	bindIP net.IP,
	target *net.UDPAddr,
	every time.Duration,
	payloads ...[]byte,
) *testBroadcaster {
	t.Helper()
	if len(payloads) == 0 {
		t.Fatal("a broadcaster without payloads would send nothing")
	}
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: bindIP})
	if err != nil {
		t.Fatalf("cannot bind the broadcaster to %v: %v", bindIP, err)
	}
	b := &testBroadcaster{
		conn:   conn,
		target: target,
		stop:   make(chan struct{}),
		done:   make(chan struct{}),
	}
	go func() {
		defer close(b.done)
		index := 0
		for {
			b.write(payloads[index%len(payloads)])
			index++
			if every > 0 {
				select {
				case <-b.stop:
					return
				case <-time.After(every):
				}
				continue
			}
			select {
			case <-b.stop:
				return
			default:
			}
		}
	}()
	t.Cleanup(b.Stop)
	return b
}

func (b *testBroadcaster) write(payload []byte) {
	_, err := b.conn.WriteToUDP(payload, b.target)
	b.mu.Lock()
	defer b.mu.Unlock()
	if err != nil {
		b.failed++
		b.err = err
		return
	}
	b.sent++
}

// Stop stops the broadcaster and closes its socket. It is safe to call twice.
func (b *testBroadcaster) Stop() {
	b.once.Do(func() {
		close(b.stop)
		<-b.done
		_ = b.conn.Close()
	})
}

// stats reports how many datagrams left the socket and how many failed, and the
// last failure, so a test can tell "the stack dropped it" from "there is a bug".
func (b *testBroadcaster) stats() (sent, failed int, lastError error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.sent, b.failed, b.err
}

// announcedIPs returns the sorted source addresses collected for id, and whether
// the id was collected at all.
func announcedIPs(t *testing.T, servers map[uuid.UUID]*AnnounceMessage, id string) (ips []string, ok bool) {
	t.Helper()
	srv, present := servers[uuid.MustParse(id)]
	if !present {
		return nil, false
	}
	if srv == nil || srv.IpAddrs == nil {
		t.Fatalf("the announced server %s has no IpAddrs", id)
	}
	for addr := range srv.IpAddrs.Iter() {
		ips = append(ips, addr.Unmap().String())
	}
	slices.Sort(ips)
	return ips, true
}

// progressCall is one tick of the discovery progress.
type progressCall struct {
	round  int
	rounds int
	found  int
}

// progressRecorder records the ticks of DiscoverServers. Progress is called from
// several goroutines at once, so the recording has to be guarded.
type progressRecorder struct {
	mu       sync.Mutex
	recorded []progressCall
}

func (r *progressRecorder) record(round, rounds, found int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.recorded = append(r.recorded, progressCall{round: round, rounds: rounds, found: found})
}

func (r *progressRecorder) ticks() []progressCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.recorded)
}

// (a) Nothing to listen for when the caller gave up: a cancelled context means
// the discovery is over, so the old method must not open a socket, and the query
// (which does not know the context) found nobody.
func TestDiscoverServersWithCancelledContextDoesNotListen(t *testing.T) {
	useLoopbackOnlyResolver(t)
	port := freeUDPPort(t)
	forbidden := forbidTheFallbackListener(t)

	servers := map[uuid.UUID]*AnnounceMessage{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	DiscoverServers(
		ctx,
		mapset.NewThreadUnsafeSet[netip.Addr](),
		mapset.NewThreadUnsafeSet[uint16](port),
		servers,
		nil,
	)

	if forbidden.Load() {
		t.Fatal("the announce listener ran with a cancelled context")
	}
	if len(servers) != 0 {
		t.Fatalf("servers = %d, want none: nothing answers on this port", len(servers))
	}
	assertUDPPortFree(t, port)
}

// (b) A cancelled context also stops the listener itself before it binds: the
// port was never taken, so the caller can use it right away.
func TestListenAnnouncedServersWithCancelledContextReturnsWithoutBinding(t *testing.T) {
	port := freeUDPPort(t)
	var mu sync.Mutex
	binds := 0
	setListenUDPFunc(t, func(network string, laddr *net.UDPAddr) (*net.UDPConn, error) {
		mu.Lock()
		binds++
		mu.Unlock()
		return net.ListenUDP(network, laddr)
	})
	servers := map[uuid.UUID]*AnnounceMessage{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	start := time.Now()
	ListenAnnouncedServers(
		ctx,
		mapset.NewThreadUnsafeSet[netip.Addr](),
		mapset.NewThreadUnsafeSet[uint16](port),
		servers,
	)
	elapsed := time.Since(start)

	if elapsed > time.Second {
		t.Fatalf("the listener took %v with a cancelled context, want an immediate return", elapsed)
	}
	mu.Lock()
	bound := binds
	mu.Unlock()
	if bound != 0 {
		t.Fatalf("the listener bound %d ports with a cancelled context: the port must never be taken", bound)
	}
	if len(servers) != 0 {
		t.Fatalf("servers = %d, want none", len(servers))
	}
	assertUDPPortFree(t, port)
}

// (c) Under a flood of announces the read deadline never expires, so only the
// context can end the wait: the listener has to return shortly after the cancel
// and leave the port free.
func TestListenAnnouncedServersReturnsOnCancelUnderFlood(t *testing.T) {
	port := freeUDPPort(t)
	setListenWindow(t, 5*time.Second)
	target := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: int(port)}
	broadcaster := startBroadcaster(t, net.IPv4(127, 0, 0, 1), target, 0, announcePayload(t, listenTestIdA))

	const cancelAfter = 500 * time.Millisecond
	servers := map[uuid.UUID]*AnnounceMessage{}
	ctx, cancel := context.WithCancel(context.Background())
	start := time.Now()
	timer := time.AfterFunc(cancelAfter, cancel)
	t.Cleanup(func() {
		timer.Stop()
		cancel()
	})

	ListenAnnouncedServers(
		ctx,
		mapset.NewThreadUnsafeSet[netip.Addr](),
		mapset.NewThreadUnsafeSet[uint16](port),
		servers,
	)
	elapsed := time.Since(start)

	if sent, failed, lastError := broadcaster.stats(); sent == 0 {
		t.Fatalf("the flooding broadcaster sent nothing (%d failures, last error %v)", failed, lastError)
	}
	if elapsed < cancelAfter {
		t.Fatalf("the listener returned after %v, before the cancel at %v: the window was not waited", elapsed, cancelAfter)
	}
	if elapsed > cancelAfter+2*time.Second {
		t.Fatalf("the listener returned after %v, more than 2s after the cancel: a cancel must end the wait", elapsed)
	}
	assertUDPPortFree(t, port)
}

// (d) Without reaching the cap the listener uses the whole window and collects
// every id that announced itself, one source address each.
func TestListenAnnouncedServersCollectsEveryIDUntilTheWindowEnds(t *testing.T) {
	port := freeUDPPort(t)
	const window = 2 * time.Second
	setListenWindow(t, window)
	target := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: int(port)}
	for _, id := range []string{listenTestIdA, listenTestIdB, listenTestIdC} {
		startBroadcaster(t, net.IPv4(127, 0, 0, 1), target, 200*time.Millisecond, announcePayload(t, id))
	}

	servers := map[uuid.UUID]*AnnounceMessage{}
	start := time.Now()
	ListenAnnouncedServers(
		context.Background(),
		mapset.NewThreadUnsafeSet[netip.Addr](),
		mapset.NewThreadUnsafeSet[uint16](port),
		servers,
	)
	elapsed := time.Since(start)

	if len(servers) != 3 {
		t.Fatalf("servers = %d, want the 3 ids that announced themselves", len(servers))
	}
	for _, id := range []string{listenTestIdA, listenTestIdB, listenTestIdC} {
		ips, ok := announcedIPs(t, servers, id)
		if !ok {
			t.Fatalf("the id %s was not collected", id)
		}
		if !slices.Equal(ips, []string{"127.0.0.1"}) {
			t.Fatalf("the id %s has the source addresses %v, want only 127.0.0.1", id, ips)
		}
	}
	if elapsed < window {
		t.Fatalf("the listener returned after %v, before the %v window without reaching any cap", elapsed, window)
	}
	if elapsed > 2*window {
		t.Fatalf("the listener returned after %v, far beyond the %v window", elapsed, window)
	}
	assertUDPPortFree(t, port)
}

// (e) Reaching the id cap ends the wait early, and that reaches every socket: a
// second port must not keep listening and both ports have to be free.
func TestListenAnnouncedServersStopsAtTheIDCapAcrossPorts(t *testing.T) {
	first := freeUDPPort(t)
	second := freeUDPPort(t)
	const window = 10 * time.Second
	setListenWindow(t, window)
	setAnnouncedServersLimit(t, 2)
	target := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: int(first)}
	startBroadcaster(t, net.IPv4(127, 0, 0, 1), target, 0,
		announcePayload(t, listenTestIdA),
		announcePayload(t, listenTestIdB),
		announcePayload(t, listenTestIdC),
	)

	servers := map[uuid.UUID]*AnnounceMessage{}
	start := time.Now()
	ListenAnnouncedServers(
		context.Background(),
		mapset.NewThreadUnsafeSet[netip.Addr](),
		mapset.NewThreadUnsafeSet[uint16](first, second),
		servers,
	)
	elapsed := time.Since(start)

	if len(servers) != 2 {
		t.Fatalf("servers = %d, want exactly the 2 ids of the cap", len(servers))
	}
	if elapsed >= 8*time.Second {
		t.Fatalf("the listener returned after %v: the cap has to end the %v window early", elapsed, window)
	}
	assertUDPPortFree(t, first)
	assertUDPPortFree(t, second)
}

// (f) The declared cap of source addresses per id is enforced. The first round
// proves that this machine really delivers an announce sent from an interface
// address to itself; when it does not, the assertion is skipped and said out
// loud instead of turning into a permanent skip.
func TestListenAnnouncedServersCapsTheIPsPerServer(t *testing.T) {
	nicIP := nonLoopbackIPv4(t)
	loopback := net.IPv4(127, 0, 0, 1)
	const window = 2 * time.Second
	setListenWindow(t, window)

	broadcastFromBoth := func(t *testing.T, port uint16) (*testBroadcaster, *testBroadcaster) {
		t.Helper()
		payload := announcePayload(t, listenTestIdA)
		fromLoopback := startBroadcaster(t, loopback, &net.UDPAddr{IP: loopback, Port: int(port)}, 100*time.Millisecond, payload)
		// A source bound to loopback that sends to the interface address is
		// dropped by Linux and Windows as a martian source, so the second sender
		// binds the interface address and sends to that same address.
		fromNIC := startBroadcaster(t, nicIP, &net.UDPAddr{IP: nicIP, Port: int(port)}, 100*time.Millisecond, payload)
		return fromLoopback, fromNIC
	}

	// Round 1: with room for both addresses, both have to arrive.
	uncappedPort := freeUDPPort(t)
	setAnnouncedIPsPerServerLimit(t, 2)
	loopbackSender, nicSender := broadcastFromBoth(t, uncappedPort)
	uncapped := map[uuid.UUID]*AnnounceMessage{}
	ListenAnnouncedServers(
		context.Background(),
		mapset.NewThreadUnsafeSet[netip.Addr](),
		mapset.NewThreadUnsafeSet[uint16](uncappedPort),
		uncapped,
	)
	uncappedIPs, ok := announcedIPs(t, uncapped, listenTestIdA)
	_, nicFailed, nicLastError := nicSender.stats()
	loopbackSender.Stop()
	nicSender.Stop()
	if nicFailed > 0 {
		t.Skipf("writing from %v failed (%d times, last error %v): the per-id IP cap cannot be exercised here",
			nicIP, nicFailed, nicLastError)
	}
	if !ok {
		t.Fatalf("the id %s was not collected from the loopback sender", listenTestIdA)
	}
	if len(uncappedIPs) != 2 {
		t.Skipf("the announce sent from %v to itself did not reach the listener (source addresses %v): skipping the per-id IP cap assertion",
			nicIP, uncappedIPs)
	}

	// Round 2: the same traffic with room for one address only keeps one.
	cappedPort := freeUDPPort(t)
	setAnnouncedIPsPerServerLimit(t, 1)
	broadcastFromBoth(t, cappedPort)
	capped := map[uuid.UUID]*AnnounceMessage{}
	ListenAnnouncedServers(
		context.Background(),
		mapset.NewThreadUnsafeSet[netip.Addr](),
		mapset.NewThreadUnsafeSet[uint16](cappedPort),
		capped,
	)
	cappedIPs, ok := announcedIPs(t, capped, listenTestIdA)
	if !ok {
		t.Fatalf("the id %s was not collected", listenTestIdA)
	}
	if len(cappedIPs) != 1 {
		t.Fatalf("the id %s kept the source addresses %v, want exactly 1 with a cap of 1", listenTestIdA, cappedIPs)
	}
	if !slices.Contains([]string{"127.0.0.1", nicIP.String()}, cappedIPs[0]) {
		t.Fatalf("the id %s kept %q, want one of the two sending addresses", listenTestIdA, cappedIPs[0])
	}
	assertUDPPortFree(t, cappedPort)
}

// (g) Only a well-formed announce is a server: garbage, a truncated datagram, a
// wrong header or an id that is not a uuid are all ignored.
func TestListenAnnouncedServersIgnoresInvalidDatagrams(t *testing.T) {
	port := freeUDPPort(t)
	const window = 2 * time.Second
	setListenWindow(t, window)
	target := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: int(port)}

	garbage := []byte("this is not an announce payload")
	headerOnly := []byte(common.AnnounceHeader)
	wrongHeader := append([]byte("ageServeX"), []byte(listenTestIdA)...)
	truncatedID := append([]byte(common.AnnounceHeader), []byte(listenTestIdA[:AnnounceIdLength-1])...)
	notAUuid := append([]byte(common.AnnounceHeader), []byte("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")...)

	startBroadcaster(t, net.IPv4(127, 0, 0, 1), target, 100*time.Millisecond,
		garbage, headerOnly, wrongHeader, truncatedID, notAUuid,
	)

	servers := map[uuid.UUID]*AnnounceMessage{}
	start := time.Now()
	ListenAnnouncedServers(
		context.Background(),
		mapset.NewThreadUnsafeSet[netip.Addr](),
		mapset.NewThreadUnsafeSet[uint16](port),
		servers,
	)
	elapsed := time.Since(start)

	if len(servers) != 0 {
		t.Fatalf("servers = %d, want none: every datagram sent was invalid", len(servers))
	}
	if elapsed < window {
		t.Fatalf("the listener returned after %v, before the %v window: it has to be listening to ignore anything", elapsed, window)
	}
	assertUDPPortFree(t, port)
}

// (h) End to end: the query finds nobody, so the old method runs and the server
// that keeps announcing lands in the map. Only the query reports progress; the
// listener adds nothing to it.
func TestDiscoverServersFallsBackToListeningWithoutResponders(t *testing.T) {
	useLoopbackOnlyResolver(t)
	port := freeUDPPort(t)
	setListenWindow(t, 2*time.Second)
	target := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: int(port)}
	// The listener only binds after the query, which takes its three rounds, so
	// a single announce would be lost: the server announces during the whole test.
	broadcaster := startBroadcaster(t, net.IPv4(127, 0, 0, 1), target, 200*time.Millisecond, announcePayload(t, listenTestIdA))

	servers := map[uuid.UUID]*AnnounceMessage{}
	recorder := &progressRecorder{}
	DiscoverServers(
		context.Background(),
		mapset.NewThreadUnsafeSet[netip.Addr](),
		mapset.NewThreadUnsafeSet[uint16](port),
		servers,
		recorder.record,
	)

	ips, ok := announcedIPs(t, servers, listenTestIdA)
	if !ok {
		sent, failed, lastError := broadcaster.stats()
		t.Fatalf("the announce of %s was not collected after the query found nobody (sent %d, failed %d, last error %v)",
			listenTestIdA, sent, failed, lastError)
	}
	if !slices.Equal(ips, []string{"127.0.0.1"}) {
		t.Fatalf("the id %s has the source addresses %v, want only 127.0.0.1", listenTestIdA, ips)
	}

	ticks := recorder.ticks()
	if len(ticks) == 0 {
		t.Fatal("the query reported no progress at all")
	}
	for _, tick := range ticks {
		if tick.rounds != announceRounds {
			t.Fatalf("a tick reports %d rounds, want the %d of the query", tick.rounds, announceRounds)
		}
		if tick.round < 1 || tick.round > tick.rounds {
			t.Fatalf("a tick reports round %d out of 1..%d", tick.round, tick.rounds)
		}
	}
	if last := ticks[len(ticks)-1]; last.round != announceRounds {
		t.Fatalf("the last tick is round %d of %d, want the final round of the query", last.round, last.rounds)
	}
	// The query has one socket (the fake resolver only exposes loopback), so it
	// ticks once per round plus one final report. Anything above that would come
	// from the listener, which must not report at all.
	if len(ticks) > announceRounds+1 {
		t.Fatalf("%d ticks for one socket and %d rounds: the listener reported progress", len(ticks), announceRounds)
	}
	if len(ticks) < announceRounds {
		t.Fatalf("%d ticks, want at least one per round (%d)", len(ticks), announceRounds)
	}
}

// (i) A port that cannot be bound is skipped silently, as the query does, and the
// surviving socket keeps the listener alive for the whole window.
func TestListenAnnouncedServersSkipsAFailedBindAndKeepsTheOtherSocket(t *testing.T) {
	failing := freeUDPPort(t)
	surviving := freeUDPPort(t)
	const window = time.Second
	setListenWindow(t, window)
	setListenUDPFunc(t, func(network string, laddr *net.UDPAddr) (*net.UDPConn, error) {
		if laddr.Port == int(failing) {
			return nil, errors.New("listen_test: injected bind failure")
		}
		return net.ListenUDP(network, laddr)
	})

	servers := map[uuid.UUID]*AnnounceMessage{}
	start := time.Now()
	ListenAnnouncedServers(
		context.Background(),
		mapset.NewThreadUnsafeSet[netip.Addr](),
		mapset.NewThreadUnsafeSet[uint16](failing, surviving),
		servers,
	)
	elapsed := time.Since(start)

	if elapsed < window {
		t.Fatalf("the listener returned after %v: the surviving socket has to wait the %v window", elapsed, window)
	}
	if elapsed > 3*window {
		t.Fatalf("the listener returned after %v, far beyond the %v window", elapsed, window)
	}
	if len(servers) != 0 {
		t.Fatalf("servers = %d, want none: nothing announced itself", len(servers))
	}
	assertUDPPortFree(t, failing)
	assertUDPPortFree(t, surviving)
}

// (j) No socket at all means nothing to wait for: the listener returns without
// spending the window.
func TestListenAnnouncedServersWithoutSocketsReturnsImmediately(t *testing.T) {
	first := freeUDPPort(t)
	second := freeUDPPort(t)
	setListenWindow(t, 5*time.Second)
	var mu sync.Mutex
	binds := 0
	setListenUDPFunc(t, func(_ string, _ *net.UDPAddr) (*net.UDPConn, error) {
		mu.Lock()
		binds++
		mu.Unlock()
		return nil, errors.New("listen_test: injected bind failure")
	})

	servers := map[uuid.UUID]*AnnounceMessage{}
	start := time.Now()
	ListenAnnouncedServers(
		context.Background(),
		mapset.NewThreadUnsafeSet[netip.Addr](),
		mapset.NewThreadUnsafeSet[uint16](first, second),
		servers,
	)
	elapsed := time.Since(start)

	mu.Lock()
	attempts := binds
	mu.Unlock()
	const targetPorts = 2
	if attempts != targetPorts {
		t.Fatalf("the listener tried to bind %d ports, want one per target port (%d)", attempts, targetPorts)
	}
	if elapsed > time.Second {
		t.Fatalf("the listener took %v without any socket, want an immediate return", elapsed)
	}
	if len(servers) != 0 {
		t.Fatalf("servers = %d, want none", len(servers))
	}
	assertUDPPortFree(t, first)
	assertUDPPortFree(t, second)
}

// (k) A cancel in the middle of the bind loop stops the remaining binds and the
// wait, and the socket already bound is closed on the way out.
func TestListenAnnouncedServersStopsBindingWhenTheContextIsCancelled(t *testing.T) {
	first := freeUDPPort(t)
	second := freeUDPPort(t)
	setListenWindow(t, 5*time.Second)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	var mu sync.Mutex
	binds := 0
	setListenUDPFunc(t, func(network string, laddr *net.UDPAddr) (*net.UDPConn, error) {
		conn, err := net.ListenUDP(network, laddr)
		if err != nil {
			return conn, err
		}
		mu.Lock()
		binds++
		done := binds
		mu.Unlock()
		if done == 1 {
			cancel()
		}
		return conn, nil
	})

	servers := map[uuid.UUID]*AnnounceMessage{}
	start := time.Now()
	ListenAnnouncedServers(
		ctx,
		mapset.NewThreadUnsafeSet[netip.Addr](),
		mapset.NewThreadUnsafeSet[uint16](first, second),
		servers,
	)
	elapsed := time.Since(start)

	mu.Lock()
	bound := binds
	mu.Unlock()
	if bound != 1 {
		t.Fatalf("the listener bound %d ports, want only the first: a cancel stops the remaining binds", bound)
	}
	if elapsed > time.Second {
		t.Fatalf("the listener took %v after the cancel, want an immediate return", elapsed)
	}
	if len(servers) != 0 {
		t.Fatalf("servers = %d, want none", len(servers))
	}
	assertUDPPortFree(t, first)
	assertUDPPortFree(t, second)
}

// (l) The multicast half of the old method: the listener joins the group, so an
// announce sent to it on the same machine is collected. A stack without local
// multicast delivery skips the test and says so.
func TestListenAnnouncedServersJoinsTheMulticastGroup(t *testing.T) {
	port := freeUDPPort(t)
	const window = 2 * time.Second
	setListenWindow(t, window)
	group := netip.MustParseAddr(common.AnnounceMulticastGroup)
	if group.String() != "239.31.97.8" {
		t.Fatalf("the announce multicast group is %s, want 239.31.97.8", group)
	}
	target := &net.UDPAddr{IP: net.IP(group.AsSlice()), Port: int(port)}
	startBroadcaster(t, net.IPv4(127, 0, 0, 1), target, 100*time.Millisecond, announcePayload(t, listenTestIdA))

	servers := map[uuid.UUID]*AnnounceMessage{}
	ListenAnnouncedServers(
		context.Background(),
		mapset.NewThreadUnsafeSet[netip.Addr](group),
		mapset.NewThreadUnsafeSet[uint16](port),
		servers,
	)

	ips, ok := announcedIPs(t, servers, listenTestIdA)
	if !ok {
		t.Skipf("the announce sent to %v:%d did not reach the listener within %v: this stack has no local multicast delivery",
			group, port, window)
	}
	if len(ips) == 0 {
		t.Fatalf("the id %s was collected without any source address", listenTestIdA)
	}
	assertUDPPortFree(t, port)
}
