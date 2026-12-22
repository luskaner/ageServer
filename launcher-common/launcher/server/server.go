package server

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/luskaner/ageServer/common/uuid"

	mapset "github.com/deckarep/golang-set/v3"
	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/common/cmd"
	cmdServer "github.com/luskaner/ageServer/common/cmd/server"
	"github.com/luskaner/ageServer/common/executables"
	commonExecutor "github.com/luskaner/ageServer/common/executor/exec"
	commonProcess "github.com/luskaner/ageServer/common/process"
	"github.com/luskaner/ageServer/common/server"
	"github.com/luskaner/ageServer/launcher-common/launcher"
	"github.com/luskaner/ageServer/launcher-common/serverKill"
	"github.com/spf13/pflag"
	"golang.org/x/net/ipv4"
)

type MesuredIpAddress struct {
	Ip      net.IP
	Latency time.Duration
	// Mode is the certificate mode the listener answered with (empty for an
	// older server) and Data is that listener's announce payload.
	Mode string
	Data *server.AnnounceMessageDataSupportedLatest
}

// SelectServerIP picks the address whose certificate class the game prefers,
// falling back to an older server that sends no mode and, last, to the first
// measured address with a warning. Every caller uses it, so the address and the
// certificate read later cannot disagree.
func SelectServerIP(gameID string, addrs []MesuredIpAddress, warn func(string)) (MesuredIpAddress, bool) {
	for _, mode := range common.PreferredModes(gameID) {
		for _, addr := range addrs {
			if addr.Data != nil && addr.Data.Mode == string(mode) {
				return addr, true
			}
		}
	}
	for _, addr := range addrs {
		if addr.Data != nil && addr.Data.Mode == "" {
			return addr, true
		}
	}
	if len(addrs) > 0 {
		if warn != nil {
			warn("no listener with a preferred certificate mode; using " + addrs[0].Ip.String())
		}
		return addrs[0], true
	}
	return MesuredIpAddress{}, false
}

func StartServer(r launcher.Reporter, gameTitle string, stop string, executable string, flags *pflag.FlagSet, values *cmdServer.Values, optionsFn func(options commonExecutor.Options)) (result *commonExecutor.Result, executablePath string, ip string, data *server.AnnounceMessageDataSupportedLatest) {
	executablePath = GetExecutablePath(executable)
	if executablePath == "" {
		return
	}
	var showWindow bool
	if stop == "true" {
		showWindow = false
	} else {
		showWindow = true
	}
	options := commonExecutor.Options{File: executablePath, Args: cmd.FlagSetToArgs(flags, false), ShowWindow: showWindow, Pid: true}
	optionsFn(options)
	result = options.Exec()
	if result.Success() {
		localIPs := common.NetIPSliceToNetIPSet(common.StringSliceToNetIPSlice(common.HostOrIpToIps(netip.IPv4Unspecified().String())))
		timeout := time.After(time.Duration(localIPs.Cardinality()) * (server.LatencyMeasurementCount + 1) * time.Second)
	loop:
		for {
			select {
			case <-timeout:
				break loop
			default:
				if _, measuredIpAddrs, announce := FilterServerIPs(uuid.MustParse(values.Id), "", gameTitle, localIPs); len(measuredIpAddrs) > 0 {
					if selected, ok := SelectServerIP(gameTitle, measuredIpAddrs, func(message string) {
						r.Warn("%s", message)
					}); ok {
						ip = selected.Ip.String()
						data = announce
						return
					}
				}
				if _, err := commonProcess.FindProcess(int(result.Pid)); err != nil {
					break loop
				}
			}
		}
		if _, proc, err := commonProcess.Process(executablePath); err == nil && proc != nil {
			if err = serverKill.Do(executablePath); err != nil {
				r.Fail("Failed to stop server")
				r.Fault("Error message: %s", err.Error())
				r.Fault("You may try killing it manually. Kill process server in your task manager.")
			}
		}
		result = nil
	}
	return
}

func GenerateServerCertificates(r launcher.Reporter, serverExecutablePath string, canTrustCertificate bool) (exitCode int) {
	certificateFolder := common.CertificatePairFolder(serverExecutablePath)
	if exists, cert, _, caCert, selfSignedCert, _ := common.CertificatePairs(certificateFolder); !exists || CertificateSoonExpired(cert) || CertificateSoonExpired(caCert) || CertificateSoonExpired(selfSignedCert) {
		if !canTrustCertificate {
			r.Fail("serverStart is true and canTrustCertificate is false. Certificate pair is missing or soon expired. Generate your own certificates manually.")
			exitCode = launcher.ErrServerCertMissingExpired
			return
		}
		if certificateFolder == "" {
			r.Fail("Cannot find certificate folder of the server. Make sure the folder structure of the server is correct.")
			exitCode = launcher.ErrServerCertDirectory
			return
		}
		if result := GenerateCertificatePair(certificateFolder, func(options *commonExecutor.Options) {

		}); !result.Success() {
			r.Fail("Failed to generate certificate pair. Check the folder and its permissions")
			exitCode = launcher.ErrServerCertCreate
			if result != nil {
				if result.Err != nil {
					r.Fault("Error message: %s", result.Err.Error())
				}
				if result.ExitCode != common.ErrSuccess {
					r.Fault("Exit code: %d.", result.ExitCode)
				}
			}
			return
		}
	}
	return
}

func GetExecutablePath(executable string) string {
	if executable == "auto" {
		return executables.FindPath(executables.NativeFileName(true, executables.Server))
	}
	return executable
}

func FilterServerIPs(id uuid.UUID, serverName string, gameTitle string, possibleIpAddrs mapset.Set[netip.Addr]) (actualId uuid.UUID, measuredIpAddresses []MesuredIpAddress, data *server.AnnounceMessageDataSupportedLatest) {
	for ipAddr := range possibleIpAddrs.Iter() {
		ip := common.NetIPAddrToNetIP(ipAddr)
		var ok bool
		var latency time.Duration
		var tmpData *server.AnnounceMessageDataSupportedLatest
		if ok, actualId, latency, tmpData = server.LanServerIP(id, gameTitle, ip, serverName, true, nil, false); ok {
			measuredIpAddresses = append(measuredIpAddresses, MesuredIpAddress{
				Ip:      ip,
				Latency: latency,
				Mode:    tmpData.Mode,
				Data:    tmpData,
			})
			if data == nil {
				data = tmpData
			}
		}
	}
	orderMeasuredAddresses(measuredIpAddresses, localNetwork())
	return
}

// orderMeasuredAddresses puts the addresses in the order a choice is made from:
// the machine's own network first, then the other interfaces, and loopback last,
// with latency inside each group. Without the first group every interface of a
// server on this machine answers in the same millisecond, so the winner was
// whichever the map yielded first: the same server showed a different address —
// and different hostnames — on every pass.
func orderMeasuredAddresses(addrs []MesuredIpAddress, preferred *net.IPNet) {
	slices.SortStableFunc(addrs, func(a, b MesuredIpAddress) int {
		if rank := addressRank(a.Ip, preferred) - addressRank(b.Ip, preferred); rank != 0 {
			return rank
		}
		if a.Latency != b.Latency {
			return int(a.Latency - b.Latency)
		}
		aIP, bIP := a.Ip.String(), b.Ip.String()
		switch {
		case aIP < bIP:
			return -1
		case aIP > bIP:
			return 1
		}
		return 0
	})
}

// addressRank is 0 for an address on the network this machine uses, 1 for any
// other route and 2 for loopback. Loopback is a valid last resort, but it is the
// least useful line to show for a server that also answers on a real interface.
func addressRank(ip net.IP, preferred *net.IPNet) int {
	if preferred != nil && preferred.Contains(ip) {
		return 0
	}
	if ip.IsLoopback() {
		return 2
	}
	return 1
}

// localNetwork is the network of the interface the operating system would use to
// reach the outside, or nil when it has no route. The UDP dial sends nothing: it
// only asks the routing table which local address a packet would leave from.
func localNetwork() *net.IPNet {
	conn, err := net.Dial("udp4", "192.0.2.1:9")
	if err != nil {
		return nil
	}
	defer func() { _ = conn.Close() }()
	local, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok || local.IP == nil {
		return nil
	}
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ipNet, ok := addr.(*net.IPNet)
			if ok && ipNet.IP.Equal(local.IP) {
				return ipNet
			}
		}
	}
	return nil
}

// announceRounds is how many times the announce is repeated. A single datagram
// gets lost, so the wait would be unreliable without it, and it is also what the
// progress indicator counts.
const announceRounds = 3

// Progress reports how the discovery is going: round is 1-based out of
// announceRounds, and found is how many distinct 'server's have answered so far.
// It is called from several goroutines at once.
type Progress func(round, rounds, found int)

// QueryServersWithProgress fills servers with every 'server' that answers the
// announce. The callback may be called from several goroutines at once; nil
// disables it.
func QueryServersWithProgress(
	multicastGroups mapset.Set[netip.Addr],
	targetPorts mapset.Set[uint16],
	servers map[uuid.UUID]*AnnounceMessage,
	progress Progress,
) {
	sourceToTargetAddrs := sourceToTargetUDPAddrs(
		multicastGroups,
		targetPorts,
	)
	if len(sourceToTargetAddrs) == 0 {
		return
	}
	type connTarget struct {
		conn   *net.UDPConn
		target *net.UDPAddr
	}
	var connTargets []*connTarget
	var conns []*net.UDPConn
	for source, targets := range sourceToTargetAddrs {
		//goland:noinspection GoResourceLeak
		conn, err := net.ListenUDP(
			"udp4",
			source,
		)
		if err != nil {
			continue
		}
		if slices.ContainsFunc(targets, func(addr *net.UDPAddr) bool {
			return addr.IP.IsMulticast()
		}) {
			p := ipv4.NewPacketConn(conn)
			if err = p.SetMulticastLoopback(true); err != nil {
				_ = conn.Close()
				continue
			}
		}
		conns = append(conns, conn)
		for _, target := range targets {
			connTargets = append(connTargets, &connTarget{
				conn:   conn,
				target: target,
			})
		}
	}

	defer func(connections []*net.UDPConn) {
		for _, conn := range connections {
			_ = conn.Close()
		}
	}(conns)

	if len(connTargets) == 0 {
		return
	}

	// Group targets by socket so each socket has exactly one goroutine.
	// Concurrent ReadFromUDP calls on the same socket would race on
	// SetReadDeadline and steal each other's responses.
	type socketGroup struct {
		conn    *net.UDPConn
		targets []*net.UDPAddr
	}
	var socketGroups []*socketGroup
	connIndex := make(map[*net.UDPConn]int)
	for _, ct := range connTargets {
		idx, ok := connIndex[ct.conn]
		if !ok {
			socketGroups = append(socketGroups, &socketGroup{conn: ct.conn})
			idx = len(socketGroups) - 1
			connIndex[ct.conn] = idx
		}
		socketGroups[idx].targets = append(socketGroups[idx].targets, ct.target)
	}

	data := []byte(common.AnnounceHeader)
	var serverLock sync.Mutex

	sendAndReceive := func(packetBuffer *[]byte, conn *net.UDPConn, target *net.UDPAddr, servers map[uuid.UUID]*AnnounceMessage) {
		if _, err := conn.WriteToUDP(data, target); err != nil {
			return
		}
		if err := conn.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
			return
		}
		n, addr, err := conn.ReadFromUDP(*packetBuffer)
		if err != nil {
			return
		}
		if n < len(*packetBuffer) {
			return
		}
		if string((*packetBuffer)[:len(common.AnnounceHeader)]) != common.AnnounceHeader {
			return
		}
		var parsedId uuid.UUID
		parsedId, err = uuid.Parse(string((*packetBuffer)[len(common.AnnounceHeader):]))
		if err != nil {
			return
		}
		func() {
			serverLock.Lock()
			defer serverLock.Unlock()
			var srv *AnnounceMessage
			var ok bool
			if srv, ok = servers[parsedId]; !ok {
				srv = &AnnounceMessage{
					IpAddrs: mapset.NewThreadUnsafeSet[netip.Addr](),
				}
				servers[parsedId] = srv
			}
			srv.IpAddrs.Add(common.NetIPToNetIPAddr(addr.IP))
		}()
	}

	var wg sync.WaitGroup
	for _, sg := range socketGroups {
		wg.Go(func() {
			packetBuffer := make([]byte, len(common.AnnounceHeader)+AnnounceIdLength)
			for round := 1; round <= announceRounds; round++ {
				if round > 1 {
					time.Sleep(time.Second)
				}
				for _, target := range sg.targets {
					sendAndReceive(&packetBuffer, sg.conn, target, servers)
				}
				report(progress, servers, &serverLock, round, announceRounds)
			}
		})
	}
	wg.Wait()
	report(progress, servers, &serverLock, announceRounds, announceRounds)
}

// report forwards one progress tick, if anybody is listening.
//
// found is read under the lock because the map is written by every socket
// goroutine at the same time; reading len() of it unguarded is a data race, and
// the race detector in CI is right about that.
func report(progress Progress, servers map[uuid.UUID]*AnnounceMessage, lock *sync.Mutex, round, rounds int) {
	if progress == nil {
		return
	}
	lock.Lock()
	found := len(servers)
	lock.Unlock()
	progress(round, rounds, found)
}

// announceListenWindow is how long the announce listener waits for 'server's to
// announce themselves. A variable so a test can shorten or lengthen the window.
var announceListenWindow = common.AnnounceListenWindow

// announcedServersLimit caps how many distinct ids one listen window collects.
// A variable so a test can lower the cap.
var announcedServersLimit = 16

// announcedIpsPerServerLimit caps how many source addresses one id keeps. A
// variable so a test can lower the cap.
var announcedIpsPerServerLimit = 4

// listenUDPFn is the bind seam of the announce listener: tests replace it to
// inject a failing bind or to act in the middle of the bind loop.
var listenUDPFn = net.ListenUDP

// listenAnnouncedServersFn is the fallback seam of DiscoverServers: tests
// replace it to prove the listener is or is not reached.
var listenAnnouncedServersFn = ListenAnnouncedServers

// DiscoverServers fills servers with every 'server' on the network: first by
// querying (QueryServersWithProgress, which reports progress) and, only when
// the query found nobody and the caller has not given up, by listening for the
// announces 'server's broadcast on their own initiative. The query does not
// know the context and is over (wg.Wait()) before the listener starts, so the
// two never share a mutex.
func DiscoverServers(ctx context.Context, multicastGroups mapset.Set[netip.Addr], targetPorts mapset.Set[uint16], servers map[uuid.UUID]*AnnounceMessage, progress Progress) {
	QueryServersWithProgress(multicastGroups, targetPorts, servers, progress)
	if len(servers) == 0 && ctx.Err() == nil {
		listenAnnouncedServersFn(ctx, multicastGroups, targetPorts, servers)
	}
}

// ListenAnnouncedServers is the old discovery method, kept as a fallback for
// when the query finds nobody: instead of asking, the launcher binds every
// target port on 0.0.0.0, joins the multicast groups and collects every id that
// announces itself during announceListenWindow. It reports no progress: the
// query own ticks are the only ones DiscoverServers produces.
//
// The surface this assumes is accepted knowingly:
//
//   - The ports are fixed and well known, bound on 0.0.0.0, and every datagram
//     is taken at face value: the source is never verified. Legitimate announces
//     arrive by broadcast or multicast, which do not cross routers, but nothing
//     stops off-LAN unicast with a spoofable source IP from pointing the later
//     HTTPS probes at arbitrary addresses.
//   - The id in the payload authenticates nothing: it is self-proclaimed, and
//     the /test/root probe returns the same self-proclaimed id, so an attacker
//     on the LAN serving it appears as a selectable server. That is pre-existing
//     with the query, not something the listener introduces.
//   - announcedServersLimit and announcedIpsPerServerLimit bound what one window
//     collects (memory and the size of the later probe list), not who may send:
//     there is no per-source rate limit, so under a flood every datagram still
//     costs a parse and a locked map lookup. The residual CPU is bounded by the
//     window and by the caps; a per-window datagram counter is future hardening.
//
// Explicit debt, valued and deferred: filtering the source IPs to the local
// subnets would close the off-LAN spoofed-unicast vector without losing LAN
// coverage (it would not stop supplanting by an attacker already on the LAN,
// whose source is local anyway). It stays tracked as follow-up hardening,
// together with the per-window datagram counter.
func ListenAnnouncedServers(ctx context.Context, multicastGroups mapset.Set[netip.Addr], targetPorts mapset.Set[uint16], servers map[uuid.UUID]*AnnounceMessage) {
	var lock sync.Mutex
	var conns []*net.UDPConn
	var wg sync.WaitGroup
	capReached := make(chan struct{})
	var capOnce sync.Once

	// Registered first so it runs last (LIFO): the connections close first,
	// which unblocks every reader, and only then does wg.Wait() collect them.
	defer wg.Wait()
	// The closure captures the conns variable, not a copy, so connections bound
	// after this defer was registered are closed too: every way out closes what
	// was bound.
	defer func() {
		for _, conn := range conns {
			_ = conn.Close()
		}
	}()

	windowEnd := time.Now().Add(announceListenWindow)

	for port := range targetPorts.Iter() {
		if ctx.Err() != nil {
			// The caller gave up mid-loop: bind no more. What is already bound
			// is closed by the defer.
			return
		}
		conn, err := listenUDPFn("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: int(port)})
		if err != nil {
			// A port that cannot be bound is skipped silently, as the query does.
			continue
		}
		conns = append(conns, conn)
		if multicastGroups.IsEmpty() {
			continue
		}
		interfaces, err := common.RunningNetworkInterfaces()
		if err != nil {
			// No interface list means no groups, silently.
			continue
		}
		packetConn := ipv4.NewPacketConn(conn)
		for group := range multicastGroups.Iter() {
			groupAddr := &net.UDPAddr{IP: group.AsSlice(), Port: int(port)}
			for iff := range interfaces {
				if iff.Flags&net.FlagMulticast == 0 {
					continue
				}
				// A group that cannot be joined is skipped silently.
				_ = packetConn.JoinGroup(iff, groupAddr)
			}
		}
	}

	if len(conns) == 0 {
		// Nothing bound means nothing to wait for: do not spend the window.
		return
	}

	for _, conn := range conns {
		wg.Go(func() {
			packetBuffer := make([]byte, len(common.AnnounceHeader)+AnnounceIdLength)
			for {
				// Under a flood the read deadline never expires, so only this
				// check (and the deferred close) can end the goroutine early.
				if ctx.Err() != nil {
					return
				}
				remaining := time.Until(windowEnd)
				if remaining <= 0 {
					return
				}
				readTimeout := time.Second
				if remaining < readTimeout {
					readTimeout = remaining
				}
				if err := conn.SetReadDeadline(time.Now().Add(readTimeout)); err != nil {
					return
				}
				n, addr, err := conn.ReadFromUDP(packetBuffer)
				if err != nil {
					if errors.Is(err, net.ErrClosed) {
						// The deferred close ended the listener.
						return
					}
					if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
						// A timeout only ends this iteration: the loop re-arms the
						// deadline and exits once the window is over.
						continue
					}
					return
				}
				if n < len(common.AnnounceHeader)+AnnounceIdLength {
					continue
				}
				if string(packetBuffer[:len(common.AnnounceHeader)]) != common.AnnounceHeader {
					continue
				}
				parsedId, err := uuid.Parse(string(packetBuffer[len(common.AnnounceHeader):n]))
				if err != nil {
					continue
				}
				func() {
					lock.Lock()
					defer lock.Unlock()
					srv, ok := servers[parsedId]
					if !ok {
						// The cap check and the insertion share this critical
						// section, so the map can never grow past the cap.
						if len(servers) >= announcedServersLimit {
							capOnce.Do(func() { close(capReached) })
							return
						}
						srv = &AnnounceMessage{
							IpAddrs: mapset.NewThreadUnsafeSet[netip.Addr](),
						}
						servers[parsedId] = srv
					}
					if srv.IpAddrs.Cardinality() < announcedIpsPerServerLimit {
						srv.IpAddrs.Add(common.NetIPToNetIPAddr(addr.IP))
					}
				}()
			}
		})
	}

	// Wait for the window to end, for the id cap to be reached or for the caller
	// to give up; a duration of zero or less is already expired. Any of the three
	// ends the listener: the deferred close shuts every socket (the cap
	// propagates to all of them, not just the one that reached it) and wg.Wait()
	// collects the readers.
	select {
	case <-time.After(time.Until(windowEnd)):
	case <-capReached:
	case <-ctx.Done():
	}
}

func calculateBroadcastIPv4(ip net.IP, mask net.IPMask) net.IP {
	broadcast := make(net.IP, len(ip))
	for i, b := range ip {
		broadcast[i] = b | ^mask[i]
	}
	return broadcast
}

func sourceToTargetUDPAddrs(
	multicastGroups mapset.Set[netip.Addr],
	targetPorts mapset.Set[uint16],
) (mapping map[*net.UDPAddr][]*net.UDPAddr) {
	interfaces, err := common.RunningNetworkInterfaces()
	if err != nil {
		return nil
	}
	return buildTargetAddrs(interfaces, multicastGroups, targetPorts)
}

func buildTargetAddrs(
	interfaces map[*net.Interface][]*net.IPNet,
	multicastGroups mapset.Set[netip.Addr],
	targetPorts mapset.Set[uint16],
) (mapping map[*net.UDPAddr][]*net.UDPAddr) {
	mapping = make(map[*net.UDPAddr][]*net.UDPAddr)
	if targetPorts.IsEmpty() {
		return
	}
	loopbackTargets := func(sourceAddr *net.UDPAddr) []*net.UDPAddr {
		targets := make([]*net.UDPAddr, 0, targetPorts.Cardinality())
		for port := range targetPorts.Iter() {
			targets = append(targets, &net.UDPAddr{IP: sourceAddr.IP, Port: int(port)})
		}
		return targets
	}
	loopbackSeen := false
	for iff, iffIps := range interfaces {
		for _, n := range iffIps {
			sourceAddr := &net.UDPAddr{
				IP: n.IP,
			}
			if n.IP.IsLoopback() {
				// A server on this machine is asked directly, over unicast. A
				// broadcast or a multicast datagram only reaches it when the OS
				// loops the packet back and the firewall lets the reply in, and the
				// multicast path also needs the server to have joined the group on
				// this interface; a unicast to the loopback address needs neither.
				// Multicast targets are left out on purpose: one query is enough and
				// nothing here depends on the join succeeding.
				mapping[sourceAddr] = loopbackTargets(sourceAddr)
				loopbackSeen = true
				continue
			}
			mapping[sourceAddr] = make([]*net.UDPAddr, 0)
			if iff.Flags&net.FlagBroadcast != 0 {
				for port := range targetPorts.Iter() {
					mapping[sourceAddr] = append(mapping[sourceAddr], &net.UDPAddr{
						IP:   calculateBroadcastIPv4(sourceAddr.IP.To4(), n.Mask),
						Port: int(port),
					})
				}
			}

			if !multicastGroups.IsEmpty() && iff.Flags&net.FlagMulticast != 0 {
				for multicastGroup := range multicastGroups.Iter() {
					for port := range targetPorts.Iter() {
						mapping[sourceAddr] = append(
							mapping[sourceAddr],
							&net.UDPAddr{
								IP:   multicastGroup.AsSlice(),
								Port: int(port),
							},
						)
					}
				}
			}
		}
	}
	if !loopbackSeen {
		// Some stacks do not report the loopback interface as up or give it no
		// IPv4 address; the local server still has to be asked.
		sourceAddr := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)}
		mapping[sourceAddr] = loopbackTargets(sourceAddr)
	}
	return
}
