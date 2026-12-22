package server

import (
	"net/netip"

	mapset "github.com/deckarep/golang-set/v3"

	"github.com/luskaner/ageServer/common"
)

const AnnounceIdLength = common.AnnounceIdLength

type AnnounceMessage struct {
	IpAddrs mapset.Set[netip.Addr]
}
