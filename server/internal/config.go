package internal

import (
	"github.com/luskaner/ageServer/common/battleServer"
)

type Announcement struct {
	Enabled        bool
	Broadcast      bool
	Multicast      bool
	MulticastGroup string
	Port           int
}

type BattleServer struct {
	battleServer.Base `koanf:",squash"`
}

// EmbeddedBattleServer configures a battle server that runs inside the age
// server process instead of as a separate BattleServer executable. It mirrors
// the options the external battle-server manager passes on the command line,
// except the simulation period: the game's own default is always used.
type EmbeddedBattleServer struct {
	// StartIfMissing controls when the embedded battle server starts if no
	// other battle server (configured or discovered) exists for this game.
	// Accepted values:
	//   "true" (default): always start if missing
	//   "false": never auto-start
	//   "required": start if missing for age4/athens, otherwise false
	StartIfMissing string
	Region         string
	Name           string
	IPv4           string
	BsPort         int
	WebSocketPort  int
	OutOfBandPort  int
	// LogLevel is one of none, error, warning, notice, info or debug.
	LogLevel string
}

type Game struct {
	// Hosts is read from the old Games.<id>.Hosts documents only. Hosts are
	// global now (Configuration.Hosts); the field survives so an existing
	// config.toml can be migrated instead of silently losing its bindings.
	Hosts                []string
	BattleServers        []BattleServer
	EmbeddedBattleServer EmbeddedBattleServer
}

type Games struct {
	Enabled []string
	Age1    Game
	Age2    Game
	Age3    Game
	Age4    Game
	Athens  Game
}

// Hosts are the addresses the server listens on, shared by every enabled game.
// Modern is the principal set (CA-signed leaf); Legacy is the alternative set
// (self-signed leaf) for the titles that reject the modern one.
type Hosts struct {
	Modern []string
	Legacy []string
}

type Internet struct {
	Enabled bool
	IP      string
}

// Proxy configures requests this server sends to each official service.
type Proxy struct {
	Main ProxyTarget
	Api  ProxyTarget
	Cdn  ProxyTarget
}

// ProxyTarget configures one official service.
type ProxyTarget struct {
	// OmitHeaders lists request headers removed from the requests sent to this
	// service. Empty keeps every header.
	OmitHeaders []string
}

// CustomFiles configures the /api/MatchContent/ endpoints (multiplayer
// savegame and replay upload/download). Sizes and the TTL are kept as strings
// and validated once at startup, so a typo fails the boot instead of the first
// upload.
type CustomFiles struct {
	Enabled      bool
	Folder       string
	MaxFileSize  string
	MaxTotalSize string
	Expiry       string
}

// Replays configures the replays the game uploads after a match. They are
// always stored under <resources>/responses/cloud/<game>/replays, so there is
// no folder setting. It mirrors CustomFiles: sizes and the TTL are kept as
// strings and validated once at startup.
type Replays struct {
	Enabled      bool
	MaxFileSize  string
	MaxTotalSize string
	Expiry       string
}

// Mods configures the mods API that is served on the Age of Empires hosts. It
// is the ageAPIServer library mounted in-process, so the mods keep working
// without internet instead of being forwarded upstream. Sizes are kept as
// strings and validated once at startup, like CustomFiles.
type Mods struct {
	Enabled bool
	// DBPath is the SQLite file. It defaults to resources/mods/mods.db,
	// relative to the server directory; 'auto' resolves there too.
	DBPath string
	// UploadDir holds the archives and screenshots Publish stores. It defaults
	// to resources/mods/uploads; 'auto' resolves there too.
	UploadDir string
	// MaxUploadSize caps the body of one mods request (a mod archive).
	MaxUploadSize string
	// RequireAuthForRead is kept for configuration compatibility: the
	// embedded ageAPIServer library (since v1.0.1) always follows the spec's
	// read-only visibility, so this setting no longer changes anything.
	RequireAuthForRead bool
}

// Api governs the public API tree of Age of Empires on its hosts. With
// Enabled=false none of that tree is served by this process: neither the embedded
// library nor the forward to the official service. The root server's own routes
// (/test/root, /cacert.pem/root, the signing key and shutdown) are unaffected.
type Api struct {
	Enabled bool
}

type SignConfig struct {
	// Enabled makes the server re-sign the catalogues it serves instead of
	// replaying the signatures captured alongside them in resources/responses.
	// Off by default: the captured ones are what an unmodified client accepts.
	Enabled bool

	// PlatformUserIdExceptions is a list of platform user IDs for which signing
	// is disabled even when Enabled is true. This allows selective signing:
	// when Enabled is true, all users get signed responses except those listed here.
	PlatformUserIdExceptions []string
}

// SafeConfig controls the progress the server hands to official accounts.
type SafeConfig struct {
	// Enabled accepts "auto", "true" or "false". A TOML boolean written
	// without quotes is normalized to "true"/"false" at startup.
	Enabled string

	// PlatformUserIdExceptions inverts the resolved value, like [Sign].
	PlatformUserIdExceptions []string
}

// Progression configures opt-in, server-validated persistent progression.
// Every key is false by default and Enabled is the master opt-out: category
// keys have no effect while it is false, preserving the legacy server policy.
type Progression struct {
	Enabled          bool
	XP               bool
	Ratings          bool
	Achievements     bool
	Challenges       bool
	Items            bool
	Currency         bool
	AvatarStats      bool
	PlayFabStory     bool
	PlayFabDaily     bool
	PlayFabGauntlet  bool
	PlayFabInventory bool
	PlayFabPunchCard bool
}

type Configuration struct {
	Log                    bool
	GeneratePlatformUserId bool
	Authentication         string
	Internet               Internet
	Proxy                  Proxy
	Announcement           Announcement
	Hosts                  Hosts
	Games                  Games
	CustomFiles            CustomFiles
	Replays                Replays
	Mods                   Mods
	Api                    Api
	Sign                   SignConfig
	Safe                   SafeConfig
	Progression            Progression
	Automatch              Automatch
}

// Automatch configures the Quick Match engine.
type Automatch struct {
	// AssumeQueue is the opt-in fallback used when a client asks for a pool
	// that the bundled automatchMaps.json does not know. Empty (the default)
	// rejects unknown matchTypes. "rm-solo" pairs them as 1v1 Random Map and
	// forces the resulting match to be unrated. See docs/matchmaking.md §4.1.
	AssumeQueue string
}

// Get returns the game section for gameId.
func (g *Games) Get(gameId string) *Game {
	switch gameId {
	case "age1":
		return &g.Age1
	case "age2":
		return &g.Age2
	case "age3":
		return &g.Age3
	case "age4":
		return &g.Age4
	case "athens":
		return &g.Athens
	default:
		return nil
	}
}

// Set replaces the game section for gameId.
func (g *Games) Set(gameId string, cfg Game) {
	switch gameId {
	case "age1":
		g.Age1 = cfg
	case "age2":
		g.Age2 = cfg
	case "age3":
		g.Age3 = cfg
	case "age4":
		g.Age4 = cfg
	case "athens":
		g.Athens = cfg
	}
}

// GetGameHosts is deprecated: hosts are global in Configuration.Hosts. It is
// kept for the configuration editor and tests that still read old documents.
func (cfg *Configuration) GetGameHosts(gameId string) []string {
	switch gameId {
	case "age1":
		return cfg.Games.Age1.Hosts
	case "age2":
		return cfg.Games.Age2.Hosts
	case "age3":
		return cfg.Games.Age3.Hosts
	case "age4":
		return cfg.Games.Age4.Hosts
	case "athens":
		return cfg.Games.Athens.Hosts
	default:
		return nil
	}
}

func (cfg *Configuration) GetGameBattleServers(gameId string) []BattleServer {
	switch gameId {
	case "age1":
		return cfg.Games.Age1.BattleServers
	case "age2":
		return cfg.Games.Age2.BattleServers
	case "age3":
		return cfg.Games.Age3.BattleServers
	case "age4":
		return cfg.Games.Age4.BattleServers
	case "athens":
		return cfg.Games.Athens.BattleServers
	default:
		return nil
	}
}

func (cfg *Configuration) GetGameEmbeddedBattleServer(gameId string) EmbeddedBattleServer {
	switch gameId {
	case "age1":
		return cfg.Games.Age1.EmbeddedBattleServer
	case "age2":
		return cfg.Games.Age2.EmbeddedBattleServer
	case "age3":
		return cfg.Games.Age3.EmbeddedBattleServer
	case "age4":
		return cfg.Games.Age4.EmbeddedBattleServer
	case "athens":
		return cfg.Games.Athens.EmbeddedBattleServer
	default:
		return EmbeddedBattleServer{}
	}
}
