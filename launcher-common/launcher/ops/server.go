package ops

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/netip"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/luskaner/ageServer/common/uuid"

	mapset "github.com/deckarep/golang-set/v3"
	"github.com/luskaner/ageServer/common"
	cmdServer "github.com/luskaner/ageServer/common/cmd/server"
	commonExecutor "github.com/luskaner/ageServer/common/executor/exec"
	commonLogger "github.com/luskaner/ageServer/common/logger"
	commonServer "github.com/luskaner/ageServer/common/server"
	"github.com/luskaner/ageServer/launcher-common/launcher"
	"github.com/luskaner/ageServer/launcher-common/launcher/server"
	"github.com/spf13/pflag"
)

type processedServer struct {
	server.MesuredIpAddress
	id          uuid.UUID
	safe        string
	version     string
	description string
	// label is a compact version of description, without the alternative IPs and
	// hostnames, for dialogs with little horizontal room.
	label string
	// hosts are the hostnames of the chosen address, sorted.
	hosts []string
	// addresses are every measured address with its hostnames, the chosen one
	// first.
	addresses []launcher.ServerAddress
}

func processedServers(gameTitle string, servers map[uuid.UUID]*server.AnnounceMessage) []*processedServer {
	var processed []*processedServer
	for serverId, data := range servers {
		_, measuredIPs, internalData := server.FilterServerIPs(serverId, "", gameTitle, data.IpAddrs)
		if internalData == nil {
			continue
		}
		bestAddress, ok := server.SelectServerIP(gameTitle, measuredIPs, nil)
		if !ok {
			continue
		}
		bestIP := bestAddress.Ip.String()
		bestHosts := common.IpToHosts(bestIP)
		bestHostsSlice := sortedHosts(bestHosts)
		// The preferred address first, then every other face of the same server,
		// each with the hostnames that resolve to it. A server with several
		// interfaces is one row that lists all of them, so the loopback and the
		// LAN address of a local server are both visible without becoming two
		// servers.
		addresses := []launcher.ServerAddress{{
			Ip:    bestIP,
			Hosts: bestHostsSlice,
		}}
		var alternativeIpSlice []string
		alternativeHosts := mapset.NewThreadUnsafeSet[string]()
		for _, alternativeAddress := range measuredIPs {
			if alternativeAddress.Ip.Equal(bestAddress.Ip) {
				continue
			}
			alternativeIP := alternativeAddress.Ip.String()
			alternativeHostsSet := common.IpToHosts(alternativeIP)
			addresses = append(addresses, launcher.ServerAddress{
				Ip:    alternativeIP,
				Hosts: sortedHosts(alternativeHostsSet),
			})
			alternativeHosts.Append(alternativeHostsSet.Difference(bestHosts).ToSlice()...)
			alternativeIpSlice = append(alternativeIpSlice, alternativeIP)
		}
		sort.Strings(alternativeIpSlice)
		// The alternatives are ordered by address, not by the latency of the
		// pass, so the list does not reorder itself under the reader when the
		// measurement changes which interface is a millisecond faster.
		slices.SortFunc(addresses[1:], func(a, b launcher.ServerAddress) int {
			return strings.Compare(a.Ip, b.Ip)
		})
		var alternativeHostsSlice []string
		if !alternativeHosts.IsEmpty() {
			alternativeHostsSlice = alternativeHosts.ToSlice()
			sort.Strings(alternativeHostsSlice)
		}
		var sb strings.Builder
		sb.WriteString(bestAddress.Ip.String())
		if len(alternativeIpSlice) > 0 {
			sb.WriteString(", ")
			sb.WriteString(strings.Join(alternativeIpSlice, ", "))
		}
		if len(bestHostsSlice) > 0 || len(alternativeHostsSlice) > 0 {
			sb.WriteString(" (")
			if len(bestHostsSlice) > 0 {
				sb.WriteString(strings.Join(bestHostsSlice, ", "))
			}
			if len(alternativeHostsSlice) > 0 {
				if len(bestHostsSlice) > 0 {
					sb.WriteString(", ")
				}
				sb.WriteString(strings.Join(alternativeHostsSlice, ", "))
			}
			sb.WriteString(")")
		}
		latencyMs := bestAddress.Latency.Truncate(time.Millisecond).Milliseconds()
		_, _ = fmt.Fprintf(&sb, " - %d ms (%s)", latencyMs, internalData.Version)
		processed = append(processed, &processedServer{
			id:               serverId,
			safe:             internalData.Safe,
			version:          internalData.Version,
			MesuredIpAddress: bestAddress,
			description:      sb.String(),
			// Only what decides the choice, in an order that survives a narrow
			// list: the address that will be used, the latency, the version.
			label: fmt.Sprintf("%s - %d ms (%s)",
				bestAddress.Ip.String(), latencyMs, internalData.Version,
			),
			hosts:     bestHostsSlice,
			addresses: addresses,
		})
	}
	slices.SortStableFunc(processed, func(a, b *processedServer) int {
		return int(a.Latency - b.Latency)
	})
	return processed
}

// sortedHosts returns the hostnames of a set, sorted, or nil when there is none.
func sortedHosts(hosts mapset.Set[string]) []string {
	if hosts.IsEmpty() {
		return nil
	}
	sorted := hosts.ToSlice()
	sort.Strings(sorted)
	return sorted
}

// candidates turns the processed servers into what a dialog offers, in the same
// order: the fastest first.
func candidates(procServers []*processedServer) []launcher.ServerCandidate {
	candidatesToOffer := make([]launcher.ServerCandidate, len(procServers))
	for i, procServer := range procServers {
		candidatesToOffer[i] = launcher.ServerCandidate{
			Description: procServer.description,
			Label:       procServer.label,
			Id:          procServer.id.String(),
			Ip:          procServer.Ip.String(),
			Addresses:   procServer.addresses,
			Hosts:       procServer.hosts,
			Version:     procServer.version,
			LatencyMs:   procServer.Latency.Truncate(time.Millisecond).Milliseconds(),
			Safe:        procServer.safe,
		}
	}
	return candidatesToOffer
}

// SearchServers performs one discovery round and returns the servers that
// answered, fastest first.
//
// It says nothing and asks nothing: the narration of a search belongs to whoever
// is drawing it, and a window that keeps searching while it asks calls this in a
// loop, where a spinner per round would be noise. DiscoverServersAndSelectBestIpAddr
// is the same search followed by a question, for a frontend that asks once.
//
// The context is the one of the caller's question: once it is canceled the
// discovery gives up — the query finishes its round and the fallback does not
// open its announce window — so a pass still in flight when the question is
// answered returns instead of outliving it.
func SearchServers(ctx context.Context, gameTitle string, multicastGroups mapset.Set[netip.Addr], targetPorts mapset.Set[uint16]) []launcher.ServerCandidate {
	return SearchServersWithProgress(ctx, gameTitle, multicastGroups, targetPorts, nil)
}

// SearchServersWithProgress is SearchServers with its rounds reported as they
// happen, so a window that searches while it asks can draw the bar of that
// phase. progress may be called from several goroutines at once; nil disables
// it, which is what SearchServers passes.
//
// The discovery is server.DiscoverServers: the query first and, only when
// nobody answered and the context is still live, the announce window of the
// fallback. The fallback reports no progress of its own, so the bar stays at
// its last query tick while the window is open.
func SearchServersWithProgress(ctx context.Context, gameTitle string, multicastGroups mapset.Set[netip.Addr], targetPorts mapset.Set[uint16], progress server.Progress) []launcher.ServerCandidate {
	servers := make(map[uuid.UUID]*server.AnnounceMessage)
	server.DiscoverServers(ctx, multicastGroups, targetPorts, servers, progress)
	if len(servers) == 0 {
		return nil
	}
	return candidates(processedServers(gameTitle, servers))
}

func DiscoverServersAndSelectBestIpAddr(r launcher.Reporter, stdin io.Reader, gameTitle string, singleAutoSelect bool, multicastGroups mapset.Set[netip.Addr], targetPorts mapset.Set[uint16]) (id uuid.UUID, ip net.IP, safe string, canceled bool) {
	id = uuid.Nil()
	servers := make(map[uuid.UUID]*server.AnnounceMessage)
	// The search takes a couple of seconds and prints nothing until it is over,
	// so it gets an in place line and the terminal's own progress indicator: the
	// last one is the only indicator still visible once the console has scrolled or
	// the window is in the background.
	search := launcher.ActivePresenter().Start("Looking for servers...")
	bar := launcher.ActivePresenter().BeginProgress()
	// This route has no cancelable context — session.Run only looks at the
	// canceled flag between phases — so the discovery runs to its end, query
	// and announce window of the fallback alike, and the bar is done after
	// both. The fallback reports no ticks of its own, so the bar holds its
	// last query value while the window is open.
	server.DiscoverServers(context.Background(), multicastGroups, targetPorts, servers, func(round, rounds, found int) {
		// Percentages, not fractions: the indicator has one scale and it is 0 to
		// 100. A round of zero would divide by zero, and it never happens, but the
		// clamp is the difference between a bar and a panic.
		bar.Set(round * 100 / max(rounds, 1))
	})
	bar.Done()
	// The firewall hint is the one thing the reader can act on, so it is printed
	// only when nothing answered, where it is news, and not on every run.
	if len(servers) == 0 {
		search.Info("No servers found. You might need to allow the launcher in the firewall.")
	} else {
		// The numbered list that follows is the outcome; two lines saying the same
		// thing would be noise.
		search.Stop()
	}
	if len(servers) > 0 {
		if procServers := processedServers(gameTitle, servers); len(procServers) > 0 {
			idx, ok := selectDiscoveredServer(r, procServers, singleAutoSelect, stdin)
			if i := usableServerIndex(idx, ok, len(procServers)); i >= 0 {
				selectedServer := procServers[i]
				ip = selectedServer.Ip
				id = selectedServer.id
				safe = selectedServer.safe
			} else if !ok {
				// El usuario declinó activamente (X / Cancelar / "Start own").
				// No es "no hay servidores": es una cancelación expresa.
				canceled = true
			}
		}
	}
	return
}

// selectDiscoveredServer resolves which of the processed servers to use. It
// returns the 0-based index into procServers and false when the user declined
// to pick one, in which case the caller falls back to starting its own server.
func selectDiscoveredServer(r launcher.Reporter, procServers []*processedServer, singleAutoSelect bool, stdin io.Reader) (int, bool) {
	candidatesToOffer := candidates(procServers)
	if singleAutoSelect && len(procServers) == 1 {
		// Auto-selecting still lists the candidate first: that is what the
		// console has always done before this shortcut, and the backend that
		// would have rendered the list is not rendering anything now.
		launcher.ActiveDialog().ListCandidates(candidatesToOffer)
		// Left undecorated on purpose: select_server_test.go pins this line byte
		// for byte, and a marker there would buy nothing the numbered list above
		// does not already give.
		r.Println("Auto-selecting the only found server.")
		return 0, true
	}
	return launcher.ActiveDialog().SelectServer(candidatesToOffer, stdin)
}

// usableServerIndex turns the dialog answer into a safe index into procServers.
// It returns -1 when the user declined, or when a backend reports an index that
// is out of range, so the caller starts its own server instead of indexing out
// of bounds.
func usableServerIndex(idx int, ok bool, procCount int) int {
	if !ok || idx < 0 || idx >= procCount {
		return -1
	}
	return idx
}

func (c *Config) StartServer(executable string, flags *pflag.FlagSet, values *cmdServer.Values, stop bool) (exitCode int, ip string, data *commonServer.AnnounceMessageDataSupportedLatest) {
	if !launcher.CanUseInternet {
		values.CanUseInternet = false
	}
	c.report().Step("Starting server, authorize it in firewall if needed...")
	var stopStr string
	if stop {
		stopStr = "true"
	} else {
		stopStr = "false"
	}
	var result *commonExecutor.Result
	var serverExe string
	result, serverExe, ip, data = server.StartServer(c.report(), c.gameId, stopStr, executable, flags, values, func(options commonExecutor.Options) {
		commonLogger.Println("start server", options.String())
	})
	if result.Success() {
		c.report().Ok("Server started.")
		if stop {
			c.serverExe = serverExe
		}
	} else {
		c.report().Fail("Could not start server.")
		exitCode = launcher.ErrServerStart
		if result != nil {
			if result.Err != nil {
				c.report().Fault("Error message: %s", result.Err.Error())
			}
			if result.ExitCode != common.ErrSuccess {
				c.report().Fault("Exit code: %d.", result.ExitCode)
			}
		} else {
			c.report().Detail("Try running the server manually.")
		}
	}
	return
}
