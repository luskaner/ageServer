import { useEffect, useRef, useState } from 'react';
import { Events } from '@wailsio/runtime';
import { ConfigFile, ConfigService, Configuration } from '../bindings/changeme';
import {
    AppConfig,
    AVAILABLE_GAMES,
    BattleServerConfig,
    EmbeddedBattleServerConfig,
    EmbeddedBattleServerDefaults,
    errorMessage,
} from './types';
import { GameDocumentDialog } from './components/GameDocumentDialog';
import { Screen1_FileLoad } from './components/Screen1_FileLoad';
import { Screen2_ConfigEditor } from './components/Screen2_ConfigEditor';
import { LoadingOverlay } from '@ageserver/ui';

// A file name identifies a document only while it is config.toml or a
// conventional config.<game>.toml. Anything else is loaded after the user
// chooses its game.
function isIdentifiedConfigPath(path: string): boolean {
    const name = path.split(/[\\/]/).pop()?.toLowerCase() ?? '';
    if (name === 'config.toml') return true;
    return AVAILABLE_GAMES.some((game) => name === `config.${game.id}.toml`);
}

/**
 * The embedded battle server as the engine should hold it. The document may
 * leave the table out entirely, and may leave IPv4 out: the server reads that
 * as "auto" (common/battleconfig BuildConfig), so the editor does the same
 * instead of showing the address as unset.
 */
function toEditorEmbeddedBattleServer(embedded: EmbeddedBattleServerConfig | null | undefined) {
    const value: EmbeddedBattleServerConfig = {
        StartIfMissing: 'true',
        Region: '',
        Name: '',
        IPv4: 'auto',
        BsPort: 0,
        WebSocketPort: 0,
        OutOfBandPort: 0,
        LogLevel: '',
        ...(embedded ?? {}),
    };
    if (!value.IPv4) value.IPv4 = 'auto';
    return value;
}

function toEditorConfig(config: Configuration): AppConfig {
    const game = (hosts: string[] | null, battleServers: BattleServerConfig[] | null, embeddedBattleServer: any) => ({
        Hosts: hosts ?? [],
        BattleServers: battleServers ?? [],
        EmbeddedBattleServer: toEditorEmbeddedBattleServer(embeddedBattleServer),
    });
    return {
        Log: config.Log,
        GeneratePlatformUserId: config.GeneratePlatformUserId,
        Sign: { Enabled: config.Sign.Enabled, PlatformUserIdExceptions: config.Sign.PlatformUserIdExceptions ?? [] },
        Safe: {
            Enabled: config.Safe?.Enabled ?? 'auto',
            PlatformUserIdExceptions: config.Safe?.PlatformUserIdExceptions ?? [],
        },
        Progression: {
            Enabled: config.Progression?.Enabled ?? false,
            XP: config.Progression?.XP ?? false,
            Ratings: config.Progression?.Ratings ?? false,
            Achievements: config.Progression?.Achievements ?? false,
            Challenges: config.Progression?.Challenges ?? false,
            Items: config.Progression?.Items ?? false,
            Currency: config.Progression?.Currency ?? false,
            AvatarStats: config.Progression?.AvatarStats ?? false,
            PlayFabStory: config.Progression?.PlayFabStory ?? false,
            PlayFabDaily: config.Progression?.PlayFabDaily ?? false,
            PlayFabGauntlet: config.Progression?.PlayFabGauntlet ?? false,
            PlayFabInventory: config.Progression?.PlayFabInventory ?? false,
            PlayFabPunchCard: config.Progression?.PlayFabPunchCard ?? false,
        },
        Authentication: config.Authentication as AppConfig['Authentication'],
        Internet: config.Internet,
        Proxy: {
            Main: { OmitHeaders: config.Proxy?.Main?.OmitHeaders ?? [] },
            Api: { OmitHeaders: config.Proxy?.Api?.OmitHeaders ?? [] },
            Cdn: { OmitHeaders: config.Proxy?.Cdn?.OmitHeaders ?? [] },
        },
        Hosts: {
            Modern: config.Hosts?.Modern ?? ['0.0.0.0'],
            Legacy: config.Hosts?.Legacy ?? [],
        },
        Games: {
            Enabled: config.Games.Enabled ?? [],
            age1: game(config.Games.age1.Hosts, config.Games.age1.BattleServers, config.Games.age1.EmbeddedBattleServer),
            age2: game(config.Games.age2.Hosts, config.Games.age2.BattleServers, config.Games.age2.EmbeddedBattleServer),
            age3: game(config.Games.age3.Hosts, config.Games.age3.BattleServers, config.Games.age3.EmbeddedBattleServer),
            age4: game(config.Games.age4.Hosts, config.Games.age4.BattleServers, config.Games.age4.EmbeddedBattleServer),
            athens: game(config.Games.athens.Hosts, config.Games.athens.BattleServers, config.Games.athens.EmbeddedBattleServer),
        },
        Announcement: config.Announcement,
        CustomFiles: {
            ...config.CustomFiles,
            MaxFileSize: toEditorSize(config.CustomFiles.MaxFileSize),
            MaxTotalSize: toEditorSize(config.CustomFiles.MaxTotalSize),
        },
        Replays: config.Replays ?? {
            Enabled: true,
            MaxFileSize: '32MB',
            MaxTotalSize: '1GB',
            Expiry: '-1s',
        },
        Api: {
            Enabled: config.Api?.Enabled ?? true,
        },
        Mods: {
            Enabled: config.Mods?.Enabled ?? true,
            DBPath: config.Mods?.DBPath ?? 'resources/mods/mods.db',
            UploadDir: config.Mods?.UploadDir ?? 'resources/mods/uploads',
            MaxUploadSize: toEditorSize(config.Mods?.MaxUploadSize ?? '256MB'),
            RequireAuthForRead: config.Mods?.RequireAuthForRead ?? false,
        },
    };
}

/**
 * The server also reads single-letter sizes (32M, 256G): the editor offers MB
 * and GB only, so those spellings are taken as their full unit.
 */
function toEditorSize(size: string): string {
    return size.replace(/^(\d+)\s*M$/i, '$1MB').replace(/^(\d+)\s*G$/i, '$1GB');
}

export function App() {
    const [loadedFile, setLoadedFile] = useState<ConfigFile | null>(null);
    const [pendingGamePath, setPendingGamePath] = useState<string | null>(null);
    const [errorMsg, setErrorMsg] = useState<string | null>(null);
    // A document is read, parsed and validated in Go before the editor mounts:
    // the overlay keeps the window honest while that happens.
    const [busyLabel, setBusyLabel] = useState<string | null>(null);
    // The editor keeps its form state from the moment it mounts, so loading a
    // different document while it is open has to remount it: the key changes on
    // every load, including dropping the same file again after editing it.
    const [loadKey, setLoadKey] = useState(0);
    const hasStartedLoading = useRef(false);
    // Values the server resolves for an embedded battle server the document
    // does not describe. Go owns them (`configservice.go` mirrors
    // server/internal/cmd/root.go and common/battleconfig), so the editor never
    // carries a second copy that can drift.
    const [embeddedDefaults, setEmbeddedDefaults] = useState<
        Record<string, EmbeddedBattleServerDefaults | undefined> | undefined
    >();

    useEffect(() => {
        let cancelled = false;
        ConfigService.EmbeddedBattleServerDefaults()
            .then((defaults) => {
                if (!cancelled) setEmbeddedDefaults(defaults ?? undefined);
            })
            .catch(() => {
                // Without them the editor falls back to plain placeholders.
            });
        return () => {
            cancelled = true;
        };
    }, []);

    const showLoadedFile = (file: ConfigFile | null) => {
        if (!file) return;
        // The document was chosen, so a question about the previous path is
        // over: leaving it open would cover the document that just loaded.
        setPendingGamePath(null);
        setLoadedFile(file);
        setLoadKey((key) => key + 1);
    };

    const loadDocument = async (label: string, request: () => Promise<ConfigFile | null>) => {
        setBusyLabel(label);
        try {
            showLoadedFile(await request());
        } catch (error) {
            setErrorMsg(errorMessage(error));
        } finally {
            setBusyLabel(null);
        }
    };

    const openConfigFile = () => {
        setErrorMsg(null);
        void loadDocument('Opening configuration…', () => ConfigService.OpenConfigFile());
    };

    const openConfigPath = (path: string) => {
        setErrorMsg(null);
        if (!isIdentifiedConfigPath(path)) {
            setPendingGamePath(path);
            return;
        }
        void loadDocument('Opening configuration…', () => ConfigService.OpenConfigFileAtPath(path));
    };

    const selectConfigFile = () => {
        setErrorMsg(null);
        ConfigService.SelectConfigFilePath()
            .then((path) => {
                if (path) openConfigPath(path);
            })
            .catch((error: unknown) => setErrorMsg(errorMessage(error)));
    };

    const openAsGame = (gameId: string) => {
        if (!pendingGamePath) return;
        const path = pendingGamePath;
        setPendingGamePath(null);
        setErrorMsg(null);
        void loadDocument('Opening configuration…', () => ConfigService.OpenConfigFileAsGame(path, gameId));
    };

    const createConfigFile = () => {
        setErrorMsg(null);
        void loadDocument('Creating configuration…', () => ConfigService.OpenTemplate());
    };

    // A per-game document is a document of its own: creating one loads only
    // that file, and the editor never holds it together with config.toml.
    const createGameConfigFile = (gameId: string) => {
        setErrorMsg(null);
        void loadDocument('Creating configuration…', () => ConfigService.OpenGameTemplate(gameId));
    };

    // Try the default configuration on startup. When there is none the load
    // screen stays in place: the picker only opens when the user asks for it.
    useEffect(() => {
        if (hasStartedLoading.current) return;
        hasStartedLoading.current = true;
        openConfigFile();
    }, []);

    useEffect(() => {
        return Events.On('files-dropped', (event) => {
            const data = event.data as { files?: string[] } | undefined;
            const droppedPath = data?.files?.[0];
            if (!droppedPath) {
                setErrorMsg('No file path was received from the dropped item.');
                return;
            }
            openConfigPath(droppedPath);
        });
    }, []);

    return (
        <>
            {loadedFile ? (
                <Screen2_ConfigEditor
                    key={loadKey}
                    initialConfig={toEditorConfig(loadedFile.config!)}
                    backendValidationErrors={loadedFile.validationErrors ?? []}
                    embeddedDefaults={embeddedDefaults}
                    fileName={loadedFile.path}
                    isNew={loadedFile.new ?? !loadedFile.path}
                    documentKind={loadedFile.kind === 'game' ? 'game' : 'main'}
                    documentGame={loadedFile.game || undefined}
                    suggestedName={loadedFile.suggestedName || undefined}
                    onSaved={showLoadedFile}
                    onBack={() => setLoadedFile(null)}
                />
            ) : (
                <Screen1_FileLoad
                    onSelectConfig={selectConfigFile}
                    onCreateConfig={createConfigFile}
                    onCreateGameConfig={createGameConfigFile}
                    errorMsg={errorMsg || undefined}
                    validationErrors={[]}
                />
            )}
            <GameDocumentDialog
                opened={pendingGamePath !== null}
                path={pendingGamePath ?? ''}
                onSelect={openAsGame}
                onClose={() => setPendingGamePath(null)}
            />
            <LoadingOverlay opened={busyLabel !== null} label={busyLabel ?? undefined} />
        </>
    );
}

export default App;
