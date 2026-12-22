package ip

import (
	"errors"
	"net"
	"net/netip"
	"time"

	mapset "github.com/deckarep/golang-set/v3"
	"github.com/luskaner/ageServer/common"
	commonLogger "github.com/luskaner/ageServer/common/logger"
	"golang.org/x/net/ipv4"
)

// directedBroadcastIPv4 returns the directed broadcast address of an IPv4
// interface address, ip | ^mask. It returns nil when the address or the mask
// are not IPv4.
func directedBroadcastIPv4(ip net.IP, mask net.IPMask) net.IP {
	ip4 := ip.To4()
	if ip4 == nil {
		return nil
	}
	if len(mask) == net.IPv6len {
		mask = mask[net.IPv6len-net.IPv4len:]
	}
	if len(mask) != net.IPv4len {
		return nil
	}
	broadcast := make(net.IP, net.IPv4len)
	for idx := range net.IPv4len {
		broadcast[idx] = ip4[idx] | ^mask[idx]
	}
	return broadcast
}

// BroadcastConnections returns one connected UDP socket per (interface IPv4,
// destination) pair of every running interface: with directed=true the directed
// broadcast of the interface address (ip | ^mask) plus one per multicast group;
// with directed=false only the multicast group pairs, and no directed broadcast
// conn is ever created. The loopback interface is treated like any other and no
// interface flag is required.
//
// With directed=false and an empty group set there is nothing to dial, so it
// returns nil, nil without enumerating the interfaces.
//
// It keeps QueryConnections' convention: the error comes first and the groups
// before the port. Only the interface enumeration failure is returned as err;
// a pair that cannot be dialed is logged and skipped.
func BroadcastConnections(multicastGroups mapset.Set[netip.Addr], port int, directed bool) (err error, conns []*net.UDPConn) {
	if !directed && multicastGroups.IsEmpty() {
		return nil, nil
	}
	var interfaces map[*net.Interface][]*net.IPNet
	interfaces, err = common.RunningNetworkInterfaces()
	if err != nil {
		return
	}
	for iff, nets := range interfaces {
		for _, ipNet := range nets {
			ip := ipNet.IP.To4()
			if ip == nil {
				continue
			}
			if directed {
				if broadcast := directedBroadcastIPv4(ip, ipNet.Mask); broadcast != nil {
					conn, dialErr := net.DialUDP("udp4", &net.UDPAddr{IP: ip}, &net.UDPAddr{IP: broadcast, Port: port})
					if dialErr != nil {
						commonLogger.Printf("Failed to dial the directed broadcast %s from %s on interface %s: %s\n", broadcast, ip, iff.Name, dialErr)
					} else {
						conns = append(conns, conn)
					}
				}
			}
			for multicastGroup := range multicastGroups.Iter() {
				groupIP := multicastGroup.AsSlice()
				conn, dialErr := net.DialUDP("udp4", &net.UDPAddr{IP: ip}, &net.UDPAddr{IP: groupIP, Port: port})
				if dialErr != nil {
					commonLogger.Printf("Failed to dial the multicast group %s from %s on interface %s: %s\n", multicastGroup, ip, iff.Name, dialErr)
					continue
				}
				// Loop the group datagrams back so the servers on this host
				// also hear them; emitting does not require joining the group.
				if loopErr := ipv4.NewPacketConn(conn).SetMulticastLoopback(true); loopErr != nil {
					commonLogger.Printf("Failed to set multicast loopback on %s from %s on interface %s: %s\n", multicastGroup, ip, iff.Name, loopErr)
					_ = conn.Close()
					continue
				}
				conns = append(conns, conn)
			}
		}
	}
	return
}

// EmitAnnouncements writes the announcement payload on every conn immediately
// and then on each tick of every. It is synchronous: the caller runs it in its
// own goroutine. It only returns when a write fails because a conn was closed;
// any other write error is logged once per conn and the emission continues.
func EmitAnnouncements(conns []*net.UDPConn, every time.Duration) {
	data := announcementData()
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	failed := make(map[*net.UDPConn]bool)
	emit := func() bool {
		for _, conn := range conns {
			if _, err := conn.Write(data); err != nil {
				if errors.Is(err, net.ErrClosed) {
					return false
				}
				if !failed[conn] {
					failed[conn] = true
					commonLogger.Printf("Failed to emit the announcement on %s: %s\n", conn.LocalAddr(), err)
				}
			}
		}
		return true
	}
	if !emit() {
		return
	}
	for range ticker.C {
		if !emit() {
			return
		}
	}
}
