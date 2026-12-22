package common

import "time"

const AnnouncePort = 31978

// AnnouncePath is the announcement probe the server answers on every host of a
// title, the route the launcher queries to tell whether the host is up. It is
// one of the server's own routes, under /test so the probe and the API
// library's diagnostics share one namespace.
const AnnouncePath = "test/root"

// ApiTestPath is the liveness probe of the API server, the library's own route.
// A standalone API server answers it on port 443 and it is what the launcher
// checks before trusting its certificate.
const ApiTestPath = "test"

const AnnounceMulticastGroup = "239.31.97.8"
const AnnounceHeader = Name

// AnnounceIdLength is the length in bytes of the textual server id (a UUID in
// its text form) that follows AnnounceHeader in an announcement payload.
const AnnounceIdLength = 36

// AnnounceBroadcastEvery is the period between two announcements emitted by a
// server.
const AnnounceBroadcastEvery = 10 * time.Second

// AnnounceListenWindow is how long a listener waits for announcements.
const AnnounceListenWindow = 15 * time.Second

const IdHeader = "X-Id"
const VersionHeader = "X-Version"

//goland:noinspection GoUnusedConst
const (
	// AnnounceVersion0 : 1.1.X - v1.4.X
	AnnounceVersion0 = iota
	// AnnounceVersion1 : v1.5.X - v1.10.X
	AnnounceVersion1
	// AnnounceVersion2 (v1.11.X and higher) no longer sends any extra data, '/test/root' is supposed to be queried to get it
	AnnounceVersion2
)

var AnnounceVersionLatest = AnnounceVersion2

// Version 1.0.X no additional data was sent

// AnnounceMessageData000 Empty interface equivalent when no struct was used to allow for a future expansion
// 1.1.X - v1.4.X
type AnnounceMessageData000 struct {
}

// AnnounceMessageData001 adds the games supported as not only age2 is supported
// v1.5.X - v1.10.X
type AnnounceMessageData001 struct {
	GameTitles []string
}

// AnnounceMessageData002 sends a single game title (as announcements are separated by game), version
// and the certificate mode of the listener that answered. Mode is empty when an
// older server does not send it; older launchers ignore the extra field.
// v1.11.X and higher
type AnnounceMessageData002 struct {
	GameTitle string
	Version   string
	Mode      string `json:",omitempty"`
	// Safe is the configured [Safe] mode: "auto", "true" or "false". It is
	// empty from servers that predate the field; older launchers ignore it.
	Safe string `json:",omitempty"`
}
