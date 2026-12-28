package internal

import (
	"net/http"
	"strings"
	"time"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/common/uuid"
)

var Id uuid.UUID
var AnnounceMessageData map[string]common.AnnounceMessageData002
var GeneratePlatformUserId bool

// SignConfigRuntime holds the signing configuration at runtime.
var SignConfigRuntime struct {
	// Enabled makes the server re-sign the catalogues it serves instead of
	// replaying the signatures captured alongside them in resources/responses.
	// Off by default: the captured ones are what an unmodified client accepts.
	Enabled bool

	// PlatformUserIdExceptions is a list of platform user IDs for which signing
	// is disabled even when Enabled is true. This allows selective signing:
	// when Enabled is true, all users get signed responses except those listed here.
	PlatformUserIdExceptions []string
}

// SafeConfigRuntime holds the resolved [Safe] configuration.
var SafeConfigRuntime struct {
	Enabled                  string
	PlatformUserIdExceptions []string
}

// ProgressionConfigRuntime holds the resolved [Progression] configuration.
var ProgressionConfigRuntime Progression

// ProgressionActive reports whether one [Progression] category may create
// local progression. The master Enabled=false switch overrides category keys.
func ProgressionActive(category ProgressionCategory) bool {
	return ProgressionConfigRuntime.ProgressionActive(category)
}

// ProgressionAvatarStatsEnabled reports whether server-validated avatar-stat
// progression is active. [Safe] remains a separate per-session gate.
func ProgressionAvatarStatsEnabled() bool {
	return ProgressionActive(ProgressionAvatarStats)
}

// ProgressionMasterEnabled reports whether progressive mode is active at all.
// With it false the server keeps the legacy 2.1.0 unlock-all/default policy.
func ProgressionMasterEnabled() bool {
	return ProgressionConfigRuntime.ProgressionEnabled()
}

var CanUseInternet bool
var Authentication string

// ProxyService identifies one official service that the server sends requests
// to. Each service has its own omit list.
type ProxyService string

const (
	ProxyServiceMain ProxyService = "main"
	ProxyServiceApi  ProxyService = "api"
	ProxyServiceCdn  ProxyService = "cdn"
)

// ProxyOmitConfig lists request headers removed from requests sent to each
// official service. Set once at startup from [Proxy.Main], [Proxy.Api] and
// [Proxy.Cdn].
type ProxyOmitConfig struct {
	Main []string
	Api  []string
	Cdn  []string
}

var ProxyOmitHeaders ProxyOmitConfig

// OmitOfficialRequestHeaders removes the configured headers for one service
// from an outbound request. User-Agent is set to an empty value instead of
// deleted because net/http adds Go-http-client/1.1 when it is absent.
func OmitOfficialRequestHeaders(h http.Header, service ProxyService) {
	var configured []string
	switch service {
	case ProxyServiceMain:
		configured = ProxyOmitHeaders.Main
	case ProxyServiceApi:
		configured = ProxyOmitHeaders.Api
	case ProxyServiceCdn:
		configured = ProxyOmitHeaders.Cdn
	}
	for _, raw := range configured {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		canonical := http.CanonicalHeaderKey(name)
		if canonical == "User-Agent" {
			h["User-Agent"] = []string{""}
			continue
		}
		h.Del(canonical)
	}
}

// AutomatchAssumeQueue is the opt-in fallback for unknown matchTypes. Empty
// keeps the strict "unknown pool does not match" rule; "rm-solo" enables the
// unrated 1v1 Random Map fallback described in docs/matchmaking.md §4.1.
var AutomatchAssumeQueue string

// ReplaysEnabled and the fields below hold the resolved replay upload
// configuration. Set once at startup.
var ReplaysEnabled bool
var ReplaysMaxFileSize int64
var ReplaysMaxTotalSize int64
var ReplaysExpiry time.Duration

type AnnounceMessageDataLatest = common.AnnounceMessageData002
