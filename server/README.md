# Server

The server module represents the core of the LAN Server. It is a simple web server that listens to the game's
API requests. The server reimplements the minimum required API surface to allow the game to work in LAN mode.

## Minimum system requirements

#### Stable

- **Windows**: 7 or equivalent (10 or higher recommended).
- **Linux**: kernel 3.2 (5.10 or higher recommended, see [here](https://go.dev/wiki/Linux) for more details).
- **macOS**: Ventura v13 (Sequoia v15 or higher recommended).

Admin rights or firewall permission to listen on port 443 (https) will likely be required depending on the operating
system.

<details>
<summary>Experimental</summary>

- BSD-based (OpenBSD, DragonFly BSD, FreeBSD and NetBSD).
- Solaris-based (Solaris and Illumos).
- AIX.

Note: For the full list see [minimum requirements for Go](https://go.dev/wiki/MinimumRequirements) 1.27.

</details>

## Domains

### Main

* `aoe-api.reliclink.com`: legacy domain for AoE I: DE, AoE II: DE, AoE III: DE and AoE IV: AE.
* `*.worldsedgelink.com`: current domain for all games.
* `aoe-api.worldsedgelink.com` and `andromeda-live-releaseNN-api.worldsedgelink.com` are served from the same listener
  as the rest, which is what makes the public `/community/` API reachable on its official host.

#### AoE 2: DE - Steam macOS

* `arthurlive-api.worldsedgelink.com`: legacy exclusive domain.
* `arthurlive-release<N>-api.worldsedgelink.com`: current exclusive domain. `N` starts at 1 and the releases beyond
  the statically known ones are discovered via DNS when internet access is available.

### Playfab

* `*.playfabapi.com`: currently used in AoM for Arena of the Gods content.

Requests sent to the official services can omit chosen request headers. The setting is separated by service, each with its own `OmitHeaders` list (empty by default):

- `[Proxy.Main]`: main game domain, used by authentication and the background official sync.
- `[Proxy.Api]`: Age of Empires API (`api.ageofempires.com` and `api-dr.ageofempires.com`).
- `[Proxy.Cdn]`: Age of Empires CDN (`cdn.ageofempires.com`).

### Partially proxied

- `api.ageofempires.com`: the mods API (`/api/v4/Mods/...`, `/api/v1/Mods/...` and `/Poll/...`) is served
  locally when `[Mods] Enabled=true` and falls back to the official proxy when it is false; the `MatchContent`
  endpoints follow the official-client condition; see [Mods](#mods) and [Custom files](#custom-files).
- `cdn.ageofempires.com`: except server status so it always shows online.

Note proxied domains only override part of the official functionality but retain the rest of it.

## Configuration

### Certificate

The easiest way to generate a self-signed certificate is by running the ``bin/genCert`` executable (more
info [here](../server-genCert) or you may leave
that to
the ```launcher``` if you are hosting and running the launcher on same PC.

#### Self-signed certificate

The self signed certificate pair (``selfsigned_cert.pem`` and ``selfsigned_key.pem``) is generated specifically for
non-AoM and non-AoE IV games.

#### Default

The default certificate pair (``cert.pem`` and ``key.pem``) serves as the default and for AoM and AoE IV. It is signed
by
`cacert.pem` certificate authority.

You can use your own certificate by (re)placing the `cert.pem` and `key.pem` files in the `resources/certificates`
directory.

### Main

The few configuration options are available in the [`config.toml`](resources/config/config.toml) file. The file is
self-explanatory and should be easy to understand.

### Progression and avatar stats

The opt-in `[Progression]` table defaults every key to `false`. `Enabled=false` is the master opt-out and keeps the
legacy 2.1.0 behavior (including its seeded avatar stats); category keys have no effect while the master is off.
With `Enabled=true`, `AvatarStats=true` allows server-validated lifetime stats from finalized match reports only:
new profiles start from an empty/evidence-based state, existing profiles are upgraded without resetting or relocking
any stored stat, and each match id is recorded atomically with the profile's stats so repeated reports cannot count
the match twice. Supported derivations are the obvious match-result counters (`STAT_TOTAL_GAMES`,
`STAT_NUM_WINS`, the AoE3 ranked equivalents) and the documented career/score counter aliases; formulas without
capture evidence (per-civ victories, ELO/offline stats, event/achievement stats, AoE4/AoM match derivations and the
AoM `STAT_GAUNTLET_REWARD_XP`/`_FAVOUR` stats owned by the Gauntlet progression writer) stay disabled.
`[Safe]` remains an independent per-session guard and takes precedence; match history is still stored when
`AvatarStats` is disabled. Client `setAvatarStatValues` writes are not treated as official progression in
progressive mode, and `/game/leaderboard/applyOfflineUpdates` stays an evidence-gated no-op because only a
local-only capture exists. See the `[Progression]` section of [`config.toml`](resources/config/config.toml).

### Login

The configuration file sent to the client upon login is `login.json` inside the game subdirectory in `resources/config`.
Some options
are
easy to understand while others might require researching.

### News

The news returned by `/game/news/getNews` are defined per game in `resources/config/<game>/news.toml`.
See [News](./news.md) for the file format and how to add items.

### Custom files

The `/api/MatchContent/` endpoints serve multiplayer savegames and replays: the host uploads the file, the
remaining players download it to restore the match. Without them the game fails with "Failed to upload/download
custom files".

They are served by the embedded `ageAPIServer` library, the same instance that serves the mods API: the
`[CustomFiles]` section is handed to it at startup, and the endpoints are mounted on the Age of Empires hosts
and on the game host. The library is built when either `[Mods] Enabled` or `[CustomFiles] Enabled` is on, so
one section can be turned off without taking the other with it, and each one only turns on its own routes.
On the Age of Empires hosts every MatchContent request follows the official-client condition: an official
client with internet keeps the official service, everything else gets the local answer the library owns:

| `[CustomFiles] Enabled` | Official client with internet | Emulated client or no internet |
|---|---|---|
| on | Upstream proxy. | Local library. |
| off | Upstream proxy. | The local library answers 404: it does not serve these endpoints. |

When both `[Mods]` and `[CustomFiles]` are disabled, no library instance is built and the host handler sees
the request: upstream proxy with internet on the API hosts, 404 without it. The game host was never
proxied, so there the answer is always the local one.

Files are stored under one folder (`resources/custom-files` by default, relative to the server directory;
`auto` resolves there too, with no per-game subfolder),
evicted oldest first to stay under the accumulated quota, and swept after the configured TTL. A `.part` file is
used while uploading; it is renamed into place once the `matchId` is known, so a crash mid-upload leaves at most
an orphan `.part` that is purged on the next startup.

The single store is also the one behavioural change of the transition from the previous per-game folders: the
numeric match id alone addresses a file, and every enabled game shares the id space. Two titles playing at the
same time can pick the same match id (each game numbers its own matches), and the second upload then replaces
the first. The request carries no game marker, so the ids cannot be partitioned; the cost is a savegame
exchange answered with the other title's file, nothing else.

The TTL is what removes a file, not a clean exit: stopping the server leaves the payloads on disk, and a later
startup removes whatever it finds older than the TTL. The index is not persisted, so after a restart those
leftovers are no longer reachable and are only reclaimed by that later startup. The prefix runs outside the
global body-size cap, and the upload raises the read deadline for its own request instead of relying on the
server-wide `ReadTimeout`.

See the `[CustomFiles]` section of [`config.toml`](resources/config/config.toml).

### Mods

The mods API of `api.ageofempires.com` (and of the AoE IV host) is served by this server through the
`github.com/luskaner/ageAPIServer` library, mounted in-process with its own SQLite database: mods keep working
without internet, where those paths used to answer 404. Every enabled game shares one database; the API selects
mods by `gameTitleId`. The same instance serves the `/api/MatchContent/` endpoints, configured by the
`[CustomFiles]` section; the library is built when either section is enabled.

| Key | Description |
|---|---|
| `Enabled` | Whether to serve the mods API locally. On serves the embedded library for every client; off falls back to the host proxy: upstream with internet, 404 without it. |
| `DBPath` | SQLite file. Defaults to `resources/mods/mods.db`, relative to the server directory; `auto` resolves there too. |
| `UploadDir` | Archives and screenshots uploaded to `Publish`. Defaults to `resources/mods/uploads`, relative to the server directory; `auto` resolves there too. |
| `MaxUploadSize` | Body cap of one mods request, which also raises the server-wide cap for those paths. |
| `RequireAuthForRead` | Makes the endpoints the specification declares anonymous require credentials. |

**Official-client condition for MatchContent.** The `Enabled` switch already decides the mods tree: on is
always local, off is always the host proxy. `/api/MatchContent/` instead selects the upstream only when the
server has internet **and** the client is official — an official client keeps the official savegame exchange,
while everything else gets the local answer. Without internet there is nothing to forward to, so the local
answer always wins. `proxyMatchContentRequest` (`internal/routes/router/mods.go`) treats a client as emulated
when its `Steam1.0` ticket can be decoded — gbe_fork emits plaintext tickets — and as official otherwise; a
real Steam ticket is opaque. A request without that header counts as official.

**Known limitation.** The Steam ticket of a request is parsed, not verified: a ticket that carries no SteamID64 is
traded for a stable hash of the token, so a client whose ticket rotates shows up as two users in `My` and
`Subscribe`. A `/api/MatchContent/` request without an `Authorization: Steam1.0` header cannot be told apart
from an official client, so with internet it is always forwarded upstream; that includes a request that
authenticates with the `.AgeOfEmpiresServices` cookie instead of the ticket. Confirm with a capture of each title
that its MatchContent requests carry the `Steam1.0` header; until then, an emulated client with internet assumes
the risk of being proxied upstream. Without internet the local answer wins. This is a LAN server: do not expose
it to the internet expecting the mods API to be authenticated.

### Cloud

The game connects to a static cloud to download assets. The server is configured to replace the original calls to
itself. The configuration file is `cloudfilesIndex.json` inside the game subdirectory in `resources/config` and the
corresponding
files reside in the [`cloud`](resources/responses/cloud) directory.

### Age of Empires III: Definitive Edition only

#### Chat Channels

The chat channels are defined in the [`chatChannels.json`](resources/config/age3/chatChannels.json) file.

### Other static responses

The server also serves some static responses for the game to work. The files are located in
the [`responses`](resources/responses) base directory.

#### Age of Empires: Definitive Edition

- [`Item Definitions`](resources/responses/age1/itemDefinitions.json): Definitions of items. Includes rewards,
  challenges and
  other items.

#### Age of Empires II: Definitive Edition

- [`Achievements`](resources/responses/age2/achievements.json): List of achievements.
- [`Leaderboards`](resources/responses/age2/leaderboards.json): List of leaderboards.
- [`Automatch maps`](resources/responses/age2/automatchMaps.json): List of maps for automatch.
- [`Challenges`](resources/responses/age2/challenges.json): List of challenges.
- [`Presence Data`](resources/responses/age2/presenceData.json): Presence data. Basically if a player is online, offline
  or
  away.
- [`Item Definitions`](resources/responses/age2/itemDefinitions.json): Definitions of items. Includes rewards,
  challenges and
  other items.
- [`Item Bundle Items`](resources/responses/age2/itemBundleItems.json): Grouping of items into bundles.
- [`Item Locations`](resources/responses/age2/itemLocations.json): Locations of items.

#### Age of Empires III: Definitive Edition

- [`Achievements`](resources/responses/age3/achievements.json): List of achievements.
- [`Leaderboards`](resources/responses/age3/leaderboards.json): List of leaderboards.
- [`Item Definitions`](resources/responses/age3/itemDefinitions.json): Definitions of items. Includes rewards,
  challenges and
  other items.
- [`Item Locations`](resources/responses/age3/itemLocations.json): Locations of items.

#### Age of Empires IV: Anniversary Edition

- [`Achievements`](resources/responses/age4/achievements.json): List of achievements.
- [`Leaderboards`](resources/responses/age4/leaderboards.json): List of leaderboards.
- [`Automatch maps`](resources/responses/age4/automatchMaps.json): List of maps for automatch.
- [`Challenges`](resources/responses/age4/challenges.json): List of challenges.
- [`Presence Data`](resources/responses/age4/presenceData.json): Presence data. Basically if a player is online, offline
  or
  away.
- [`Item Definitions`](resources/responses/age4/itemDefinitions.json): Definitions of items. Includes rewards,
  challenges and
  other items.
- [`Item Locations`](resources/responses/age4/itemLocations.json): Locations of items.
- [`Item Bundle Items`](resources/responses/age4/itemBundleItems.json): Grouping of items into bundles.
- [`Level Rewards Table`](resources/responses/age4/levelRewardsTable.json): Level rewards table.
- [`Menu Backgrounds`](resources/responses/age4/menuBackgrounds.json): Catalogue of the main-menu backgrounds the client can display.

#### Age of Mythology: Retold

##### Main

- [`Achievements`](resources/responses/athens/achievements.json): List of achievements.
- [`Leaderboards`](resources/responses/athens/leaderboards.json): List of leaderboards.
- [`Challenges`](resources/responses/athens/challenges.json): List of challenges.
- [`Presence Data`](resources/responses/athens/presenceData.json): Presence data. Basically if a player is online,
  offline
  or
  away. Also includes the screen the player is in
- [`Item Locations`](resources/responses/athens/itemLocations.json): Locations of items.
- [`Item Definitions`](resources/responses/athens/itemDefinitions.json): Definitions of items. Includes rewards,
  challenges and
  other items.
- [`Item Bundle Items`](resources/responses/athens/itemBundleItems.json): Grouping of items into bundles.

##### Playfab

* [`public-production`](resources/responses/athens/playfab/public-production):
    * [`1`](resources/responses/athens/playfab/public-production/1): all files here are for testing purposes, or for
      pre-release game versions.
    * [`2`](resources/responses/athens/playfab/public-production/2): current version of the files:
        * [`manifest.json`](resources/responses/athens/playfab/public-production/2/manifest.json): Specifies this folder
          paths.
        * [`seasons/seasons0.json`](resources/responses/athens/playfab/public-production/2/seasons/season0.json):
          left-over when they were planning to add seasons to AotG story mode.
        * [`daily_skirmish_plus.json`](resources/responses/athens/playfab/public-production/2/daily_skirmish_plus.json):
          Specifies the settings and order for the Daily Celestial Challenges.
        * [`feature_flags.json`](resources/responses/athens/playfab/public-production/2/feature_flags.json): Feature
          flags, currently just disabling the beta tag for AotG.
        * [`known_blessings.json`](resources/responses/athens/playfab/public-production/2/known_blessings.json): Listing
          of all blessings, even blessings or levels not used. Used by the server to grant them all to the users.
        * [`gauntlet.json`](resources/responses/athens/playfab/public-production/2/gauntlet.json): General
          settings of the Challenge mode.
        * [`gauntlet_mission_poools.json`](resources/responses/athens/playfab/public-production/2/gauntlet_mission_pools.json):
          Listing of missions and their pools.

## Starting and configuring Online-like Battle Servers

See [Battle Servers](./BattleServers.md) for how to set up and start manually-configured Online-like Battle-servers.
See [Battle Server Manager](../battle-server-manager) for how to do so automatically.

### Embedded Battle Server

The server can run a battle server internally (embedded) instead of as a separate process. This is configured per game
under `Games.<game>.EmbeddedBattleServer` in `config.toml`. See [Battle Servers](./BattleServers.md#embedded-battle-server)
for details.

When started, the embedded battle server starts on server startup and stops on shutdown. It appears in the game's battle
server list like any external battle server.

**StartIfMissing** (default: `"true"`): Controls when the embedded battle server auto-starts if no external battle server
is configured (via `[[Games.<game>.BattleServers]]`) and none is detected by the battle-server-manager. Accepted values:
- `"true"` (default): always start if missing
- `"false"`: never auto-start
- `"required"`: start if missing for age4/athens, otherwise false

No explicit configuration is needed - it will use sensible defaults. To disable, set `StartIfMissing = "false"` in
`[Games.<game>.EmbeddedBattleServer]` or configure an external battle server.

## Replays

The game uploads the replay of a finished match itself. The server hands the client an upload URL in `reportMatch`
(multiplayer) and in the **report** step of `createOrReportSinglePlayer` (single player, `isComplete=1`), accepts the
upload on `/cloudfiles/` (the same endpoint that serves the downloads, with the same signature scheme), and confirms it
in `finalizeReplayUpload`. The stored file is then offered for download from the match history.

Cloud files live under `resources/responses/cloud/<game>/`:

| Folder | Contents |
|---|---|
| `builtin/` | Assets shipped with the server, indexed from `config/<game>/cloudfilesIndex.json`. Never evicted. |
| `replays/` | Replays uploaded by the game. Subject to `[Replays]` limits and expiry. |

Neither folder is configurable. The `[Replays]` section controls the upload:

| Key | Description |
|---|---|
| `Enabled` | Whether to accept replay uploads. |
| `MaxFileSize` | Maximum size of a single replay (default `32MB`). A larger `PUT` answers `413`. |
| `MaxTotalSize` | Maximum accumulated size per game (default `1GB`). The oldest replays are evicted first. |
| `Expiry` | How long a replay is kept since its last write. `0` or a negative value (e.g. `-1s`) keeps them forever. |

**Known deviation from the official service.** The official backend stores one blob per `(matchId, player, kind)`; this
server stores one per `(matchId, kind)`. When several players of the same match upload, the last upload wins and the
history lists a single replay per match instead of one per player. This keeps storage bounded on a LAN server and is
deliberate, not an oversight.

## Command Line

CLI is available with similar options as the configuration. You can see the available options with
`server -h`.

## API endpoints

For documentation on how what each endpoints does, please refer
to [LibreMatch documentation](https://wiki.librematch.org/rlink/game/start). Other endpoints are mostly
self-explanatory.

### Community API

The public `/community/` API is served alongside `/game/`. It is the object-shaped
counterpart of the game API: the same data, but as JSON objects with named fields
instead of the positional arrays the game client parses. Third-party tools
(LibreMatch's `rlink` client, overlays, statistics pages) use it.

**No authentication.** Unlike `/game/`, these routes do not require `sessionID`
and are not wrapped by `SessionMiddleware`; the official service is public too.
Only the prefix `/community/` is affected, and `/game/` keeps its 401 behaviour.

**18 endpoints are registered** across 20 paths (two of them are served under
both capitalisations, see below), including the ones that can only answer with a
stub. No documented path returns 404:

| Endpoint | Data |
|---|---|
| `GET /community/news/getNews` | complete |
| `GET /community/leaderboard/getAvailableLeaderboards` | complete |
| `GET /community/achievement/getAvailableAchievements` | complete |
| `GET /community/leaderboard/getLeaderBoard2` | complete |
| `GET /community/leaderboard/GetPersonalStat` | complete |
| `GET /community/leaderboard/GetAvatarStatForProfile` | complete (connected users only) |
| `GET /community/leaderboard/getRecentMatchHistory` | complete |
| `GET /community/leaderboard/getMatchHistory` | complete (not in the OpenAPI spec) |
| `GET /community/leaderboard/getReplayFiles` | complete (not in the OpenAPI spec) |
| `GET /community/advertisement/findAdvertisements` | complete |
| `GET /community/CommunityEvent/getAvailableCommunityEvents` | complete |
| `GET /community/external/proxysteamuserrequest` | partial: no Steam key, so `steamResults` is empty |
| `GET /community/achievement/getAchievements` | stub by design: empty arrays per profile |
| `GET /community/item/getInventoryByProfileIDs` | stub faithful to the official: empty arrays per profile |
| `GET /community/clan/find` | stub: `clans: []` |
| `GET /community/clan/getClanInfoFull` | stub: `clan: null` |
| `GET /community/item/getItems` | stub: 404 in the official service |
| `GET /community/leaderboard/getStatGroupsByProfileIDs` | stub: 404 in the official service |

Two paths are served under both capitalisations, `GetAvailableLeaderboards` and
`GetPersonalStat`, because the spec and the live service disagree on those two.
No other alias is registered: a path that is not evidenced by the spec or by a
live response would be untested surface, so the capitalisation is copied
literally everywhere else.

**Endpoints in stub are a deliberate decision, not a bug.** They return the exact
outer shape of the endpoint with `result.code = 0` so a client can parse them:

- the clan endpoints wait for a clan model (the server has none);
- `getAchievements` stays empty because serving achievements to the game client
  grants them on Xbox, and the server does not persist progress;
- `proxysteamuserrequest` has no Steam Web API key and does not proxy outbound
  requests (the `request` parameter would otherwise be a server-side request
  forgery vector);
- `getItems` and `getStatGroupsByProfileIDs` are listed in the wiki but the
  official service answers 404, so they are registered for robustness only.

**`title` and hosts.** Each title has its own official host and the `title` query
parameter must match it: `aoe-api.worldsedgelink.com` serves `age1`–`age4`, while
AoM is served from `andromeda-live-releaseNN-api.worldsedgelink.com` (and the
`athens-live-api` alias) with `title=athens`. Both hosts are served by this
server from the same listener. A title this listener does not serve answers
`HTTP 200` with `result.code = 2` instead of the official 404, so the failure is
diagnosable and a documented path never disappears. The `title` is resolved once
by a middleware that stores the game in the request context, so the handlers read
it exactly like the `/game` ones do (`models.G(r)`); a rejected title never
reaches a handler.

**Field deviations** (documented so nobody reads them as data loss):

- `country`, `clanlist_name`, `highestrank`, `highestranklevel`, `regionrank`,
  `regionranktotal`, `disputes`, `drops` and `steamlobbyid` have no source in
  this server and are served as `""`, `0` or `-1`;
- `newsimage`/`newsbody` carry the raw text because this server has no
  localisation table, so the `locstringid` fields are `-1`;
- `matchurls[].profile_id` is the match creator, not the player that uploaded the
  replay: the stored index keeps one replay per `(matchId, kind)` and does not
  record the uploader;
- replay URLs carry no SAS signature, unlike the official service.

**Privacy note.** `findAdvertisements` lists the LAN lobbies with the same
visibility the game client gets, and it deliberately never exposes lobby
passwords, observer passwords or the internal advertisement IP. Keep in mind that
anything reaching port 443 of this server sees those lobbies. On a single-LAN
deployment this is the same exposure the game client already has.

The implementation notes, field-by-field contracts and the reasoning behind each
decision are in [`docs/community-api-implementation.md`](../docs/community-api-implementation.md).

### Menu backgrounds (AoE IV)

The AoE IV client reads its main-menu background from a type-0 community event, so the
server can show a dated background to every player. The schedule lives in
`resources/config/age4/menuBackgrounds.toml`, which is **not shipped**: without it the
endpoint behaves exactly as before. The file is read at startup, and an invalid one
stops the server with a message naming the offending entry.

See [Menu backgrounds](./menuBackgrounds.md) for the catalogue, the file format and the
publish rules.

## Ranked ladder

For Age of Empires II: Definitive Edition the 1.16.0 client expects a profile
to appear in the 1v1 ranked ladder as soon as it logs in. The server therefore
creates the corresponding ladder row with the default rating (1000) and 0 games
for every profile that logs in. The ladder listing and its `rankTotal` include
those rows: a profile with 0 games is shown at the default rating until it
plays its first ranked match. This is a deliberate product decision, not a
missing filter.

## Opt-in persistent progression

`[Progression]` is a flat table of booleans, every one `false` by default. The
master `Enabled` switch overrides every category key: with `Enabled = false` the
server keeps the legacy 2.1.0 unlock-all/static-default policy exactly and does
not create a progression document for a profile. The configurator exposes the
same keys under its **Progression** page.

| Key | Scope |
| --- | --- |
| `XP` | Server-authoritative profile XP and level from finalized matches. |
| `Ratings` | New rated ELO/MMR, placement and season changes. Match history is still stored when off. |
| `Achievements` | Server-validated achievement eligibility, earned rows and timestamps. |
| `Challenges` | Pending challenge state and trusted match-driven progress. |
| `Items` | RelicLink item ownership and the `/game` plus `/community` inventory projections. |
| `Currency` | RelicLink reward currencies. |
| `AvatarStats` | Lifetime/match avatar stats derived from trusted match reports. |
| `PlayFabStory` | AoM Season0 story-mission state and rewards. |
| `PlayFabDaily` | AoM DailySkirmishPlus reward transactions. |
| `PlayFabGauntlet` | AoM labyrinth/run state, lives, mission completion and rewards. |
| `PlayFabInventory` | Per-user AoM PlayFab item/blessing ownership. |
| `PlayFabPunchCard` | AoM PunchCard holes and dates. |

**Baseline and migration.** New profiles in progressive mode start from an
evidence-based empty state: no seeded avatar stats, no completed challenge
catalogue, no full item catalogue, no pre-completed AoM story missions and no
Gauntlet run. Existing documents are upgraded in place and never reset or
relocked: a stored challenge keeps its pending/completed state, stored items and
avatar stats are preserved, and cached official data keeps being served
independently of the local-earning flags. Back up the `userData` folder before
enabling progression on an existing deployment if you need a rollback point;
toggling a category later only affects future local writes, never stored state.

**Safe and official sync.** `[Safe]` remains an independent per-session
protection and takes precedence over local progression writes. Official
background synchronization and cached official reads continue to work while
categories are disabled.

**Atomic rewards.** A reward transaction that touches several categories (for
example a mission completion plus its item reward) is all-or-nothing: if any
required category is disabled, no part of the reward is persisted. Match
history, replays and the post-game response are always stored even when a reward
category is disabled.

**Evidence gates.** Formulas or triggers not established by reviewed captures
stay disabled and documented: client `setAvatarStatValues` writes are ignored in
progressive mode, AoE3 `challenge/updateProgress` cannot merge arbitrary fields
or append records, `applyOfflineUpdates` routes remain static no-ops, AoM daily
progress/read models and `GetPlayerCombinedInfo` inventory projections remain
empty, and unproven achievement rules stay locked. The progressive XP curve and
match XP formula are local server-side rules, not claimed official formulas.

## Docker

See [Docker](../tools/server-docker) for information.

## Exit Codes

* [Base codes](../common/errors.go).
* [Own codes](internal/errors.go).
