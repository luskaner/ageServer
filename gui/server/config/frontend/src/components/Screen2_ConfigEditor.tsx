import React, { useEffect, useRef, useState } from 'react';
import {
    ActionIcon,
    AppShell,
    Box,
    Burger,
    Button,
    Group,
    Input,
    Menu,
    Modal,
    NavLink,
    NumberInput,
    Radio,
    ScrollArea,
    Select,
    Stack,
    Text,
    Tooltip,
} from '@mantine/core';
import { useForm } from '@mantine/form';
import { useDebouncedValue, useDisclosure, useMediaQuery } from '@mantine/hooks';
import { notifications } from '@mantine/notifications';
import {
    IconAlertTriangle,
    IconAntenna,
    IconApi,
    IconBroadcast,
    IconChevronDown,
    IconCircleCheck,
    IconClock,
    IconDatabase,
    IconDeviceFloppy,
    IconFile,
    IconFiles,
    IconFolder,
    IconFolderOpen,
    IconId,
    IconLogs,
    IconMovie,
    IconNetwork,
    IconPlus,
    IconSettings,
    IconShield,
    IconShieldCheck,
    IconSignature,
    IconSpeakerphone,
    IconTrash,
    IconTrendingUp,
    IconWorld,
} from '@tabler/icons-react';
import { AppConfig, AVAILABLE_GAMES, EmbeddedBattleServerDefaults, ValidationErrors, errorMessage, fieldLabel, humanMessage } from '../types';
import { GameSection } from './GameSection';
import { IPv4Input } from './IPv4Input';
import { AppBrand, InfoBar, IssueSummary } from '@ageserver/ui';
import { SectionHeading } from '@ageserver/ui';
import { WinUICheckbox } from '@ageserver/ui';
import { AutoManualCard } from '@ageserver/ui';
import { LoadingOverlay } from '@ageserver/ui';
import { PathPickerInput } from '@ageserver/ui';
import { WINUI_NAV_ITEM_CLASS, WINUI_NAV_ITEM_CSS, WINUI_NAV_ITEM_STYLES } from '@ageserver/ui';
import { OmittedHeadersCard, ProxyServiceKey } from './OmittedHeadersCard';
import { PlatformUserIdExceptionsCard } from './PlatformUserIdExceptionsCard';
import { CheckboxSettingCard } from '@ageserver/ui';
import { SettingCard } from '@ageserver/ui';
import { UnitInput, UnitInputUnit } from './UnitInput';
import { ConfigFile, ConfigService, Configuration, ValidationError } from '../../bindings/changeme';
function toServiceConfiguration(config: AppConfig): Configuration {
    const game = (gameId: string) => ({
        // Legacy per-game hosts: the editor migrated them to the global table,
        // so they are sent empty and removed from the document on save.
        Hosts: [],
        BattleServers: config.Games[gameId]?.BattleServers ?? [],
        EmbeddedBattleServer: config.Games[gameId]?.EmbeddedBattleServer ?? {
            StartIfMissing: 'true',
            Region: '',
            Name: '',
            IPv4: 'auto',
            BsPort: 0,
            WebSocketPort: 0,
            OutOfBandPort: 0,
            SimulationPeriod: 0,
            LogLevel: '',
        },
    });
    return {
        Log: config.Log,
        GeneratePlatformUserId: config.GeneratePlatformUserId,
        Sign: { Enabled: config.Sign.Enabled, PlatformUserIdExceptions: config.Sign.PlatformUserIdExceptions },
        Safe: { Enabled: config.Safe.Enabled, PlatformUserIdExceptions: config.Safe.PlatformUserIdExceptions },
        Progression: config.Progression ?? {
            Enabled: false,
            XP: false,
            Ratings: false,
            Achievements: false,
            Challenges: false,
            Items: false,
            Currency: false,
            AvatarStats: false,
            PlayFabStory: false,
            PlayFabDaily: false,
            PlayFabGauntlet: false,
            PlayFabInventory: false,
            PlayFabPunchCard: false,
        },
        Authentication: config.Authentication,
        Internet: { Enabled: config.Internet.Enabled, IP: config.Internet.IP },
        Proxy: {
            Main: { OmitHeaders: config.Proxy?.Main?.OmitHeaders ?? [] },
            Api: { OmitHeaders: config.Proxy?.Api?.OmitHeaders ?? [] },
            Cdn: { OmitHeaders: config.Proxy?.Cdn?.OmitHeaders ?? [] },
        },
        Hosts: { Modern: config.Hosts.Modern, Legacy: config.Hosts.Legacy },
        Games: {
            Enabled: config.Games.Enabled,
            age1: game('age1'),
            age2: game('age2'),
            age3: game('age3'),
            age4: game('age4'),
            athens: game('athens'),
        },
        Announcement: config.Announcement,
        CustomFiles: config.CustomFiles,
        Replays: config.Replays ?? {
            Enabled: true,
            MaxFileSize: '32MB',
            MaxTotalSize: '1GB',
            Expiry: '-1s',
        },
        Api: config.Api ?? {
            Enabled: true,
        },
        Mods: config.Mods ?? {
            Enabled: true,
            DBPath: 'resources/mods/mods.db',
            UploadDir: 'resources/mods/uploads',
            MaxUploadSize: '256MB',
            RequireAuthForRead: false,
        },
    };
}
type GameSectionKey = `game:${string}`;
type StaticSectionKey =
    | 'general'
    | 'internet'
    | 'hosts'
    | 'announcement'
    | 'api'
    | 'replays'
    | 'sign'
    | 'safe'
    | 'progression';
type SectionKey = StaticSectionKey | GameSectionKey;
const PROXY_SERVICES: Array<{ key: ProxyServiceKey; title: string; description: string }> = [
    {
        key: 'Main',
        title: 'Main domain',
        description:
            'Requests to the official game domain: authentication and background official sync. Leave empty to send every header.',
    },
    {
        key: 'Api',
        title: 'API',
        description:
            'Forwarded requests to api.ageofempires.com and api-dr.ageofempires.com. Leave empty to send every header.',
    },
    {
        key: 'Cdn',
        title: 'CDN',
        description: 'Forwarded requests to cdn.ageofempires.com. Leave empty to send every header.',
    },
];
const SECTION_LABELS: Record<StaticSectionKey, { title: string; subtitle: string }> = {
    general: { title: 'General', subtitle: 'Basic server configuration options.' },
    internet: { title: 'Internet', subtitle: 'Internet access and the address the server announces.' },
    hosts: {
        title: 'Listeners',
        subtitle: 'Addresses the server binds and the certificate each one presents.',
    },
    announcement: { title: 'Announcement', subtitle: 'Configure LAN discovery: query responses and periodic broadcast announcements.' },
    api: { title: 'API', subtitle: 'Match content storage and the mods API served by this server.' },
    replays: { title: 'Replays', subtitle: 'Uploads of the replays the game records after a match.' },
    sign: { title: 'Sign', subtitle: 'Configure catalogue signing and platform user exceptions.' },
    safe: { title: 'Safe', subtitle: 'Keep official accounts from syncing progress this server fabricates.' },
    progression: {
        title: 'Progression',
        subtitle: 'Opt-in server-validated persistent progression. Every category is off by default.',
    },
};
function isGameSection(section: SectionKey): section is GameSectionKey {
    return section.startsWith('game:');
}
function sectionInfo(section: SectionKey): { title: string; subtitle: string } {
    if (isGameSection(section)) {
        const game = AVAILABLE_GAMES.find((candidate) => `game:${candidate.id}` === section);
        return {
            title: game?.name ?? 'Game',
            subtitle: 'Battle servers and the embedded battle server for this game.',
        };
    }
    return SECTION_LABELS[section];
}
const AUTH_OPTIONS = [
    { value: 'disabled', label: 'Disabled', description: 'No authentication as it worked before.' },
    { value: 'required', label: 'Required', description: 'Authenticate the user with the official servers.' },
    {
        value: 'cached',
        label: 'Cached',
        description: 'Authenticate with the official server at least once every 30 days.',
    },
    {
        value: 'adaptive',
        label: 'Adaptive',
        description: "Resolve to 'cached' if internet is detected, or 'disabled' otherwise.",
    },
];
/** Sizes are stored with their suffix, and the server reads MB and GB. */ const SIZE_UNITS: UnitInputUnit[] = [
    { label: 'MB', storedUnit: 'MB' },
    { label: 'GB', storedUnit: 'GB' },
];
/** * The server parses Go durations, which have hours but no days: a day picked * in the dropdown is written as its 24 hours. */ const EXPIRY_UNITS: UnitInputUnit[] =
    [
        { label: 'hours', storedUnit: 'h' },
        { label: 'days', storedUnit: 'h', factor: 24 },
    ];
/** Section that owns a validation error, so the summary can jump to it. */ function sectionForField(
    field: string,
): SectionKey {
    if (field.startsWith('Games.')) {
        const gameId = field.split('.')[1];
        if (field.endsWith('.Hosts') || field.includes('.Hosts.')) return 'hosts';
        if (AVAILABLE_GAMES.some((game) => game.id === gameId)) return `game:${gameId}`;
        return 'general';
    }
    if (field.startsWith('Internet.')) return 'internet';
    if (field.startsWith('Proxy.')) return 'internet';
    if (field === 'Hosts' || field.startsWith('Hosts.')) return 'hosts';
    if (field.startsWith('Announcement.')) return 'announcement';
    if (field.startsWith('CustomFiles.')) return 'api';
    if (field.startsWith('Mods.')) return 'api';
    if (field.startsWith('Api.')) return 'api';
    if (field.startsWith('Replays.')) return 'replays';
    if (field.startsWith('Sign.')) return 'sign';
    if (field.startsWith('Safe.')) return 'safe';
    if (field.startsWith('Progression.')) return 'progression';
    return 'general';
}
/** Splits the result of the Go validation into blocking errors and warnings. */ function splitIssues(
    issues: ValidationError[] | null | undefined,
): { errors: ValidationErrors; warnings: ValidationErrors } {
    const errors: ValidationErrors = {};
    const warnings: ValidationErrors = {};
    (issues ?? []).forEach((issue) => {
        if (!issue?.field) return;
        if (issue.severity === 'warning') warnings[issue.field] = humanMessage(issue.message);
        else errors[issue.field] = humanMessage(issue.message);
    });
    return { errors, warnings };
}
/** * Keeps the messages that the live pass still reports while it reflects the * current values: one goes away as soon as its field is fine again, without * waiting for another blur. The live pass never brings a message up. */ function currentMessages(
    shown: ValidationErrors,
    live: ValidationErrors,
    liveIsCurrent: boolean,
): ValidationErrors {
    if (!liveIsCurrent) return shown;
    return Object.fromEntries(
        Object.entries(shown)
            .filter(([field]) => live[field])
            .map(([field]) => [field, live[field]]),
    );
}
/** One certificate class of the global [Hosts] table. */
const ListenerCard: React.FC<{
    title: string;
    description: string;
    list: 'Modern' | 'Legacy';
    icon: React.ReactNode;
    hosts: string[];
    errors: ValidationErrors;
    warnings: ValidationErrors;
    onChange: (list: 'Modern' | 'Legacy', index: number, value: string) => void;
    onAdd: (list: 'Modern' | 'Legacy') => void;
    onRemove: (list: 'Modern' | 'Legacy', index: number) => void;
}> = ({ title, description, list, icon, hosts, errors, warnings, onChange, onAdd, onRemove }) => {
    const [expanded, handlers] = useDisclosure(false);
    const prefix = `Hosts.${list}`;
    return (
        <SettingCard
            icon={icon}
            title={title}
            description={description}
            value={hosts.length > 0 ? hosts.join(', ') : 'None'}
            error={errors[prefix]}
            warning={warnings[prefix]}
            invalid={hosts.some((_, index) => Boolean(errors[`${prefix}.${index}`]))}
            expanded={expanded}
            onToggle={handlers.toggle}
            details={
                <Stack gap="xs" maw={520}>
                    {hosts.length === 0 && (
                        <Text size="sm" c="dimmed">
                            No address listens with this certificate class.
                        </Text>
                    )}
                    {hosts.map((host, index) => (
                        <Stack key={index} gap={4}>
                            <Group gap="sm" wrap="nowrap" justify="flex-start">
                                <IPv4Input value={host} onChange={(value) => onChange(list, index, value)} />
                                <ActionIcon
                                    variant="subtle"
                                    color="gray"
                                    size="sm"
                                    aria-label={`Remove ${list} address ${index + 1}`}
                                    onClick={() => onRemove(list, index)}
                                >
                                    <IconTrash size={16} stroke={1.6} />
                                </ActionIcon>
                            </Group>
                            {errors[`${prefix}.${index}`] && <Input.Error>{errors[`${prefix}.${index}`]}</Input.Error>}
                            {!errors[`${prefix}.${index}`] && warnings[`${prefix}.${index}`] && (
                                <Text size="xs" style={{ color: 'var(--mantine-color-warning)' }}>
                                    {warnings[`${prefix}.${index}`]}
                                </Text>
                            )}
                        </Stack>
                    ))}
                    <Button
                        variant="default"
                        size="compact-sm"
                        w="fit-content"
                        leftSection={<IconPlus size={15} stroke={1.8} />}
                        onClick={() => onAdd(list)}
                    >
                        Add address
                    </Button>
                </Stack>
            }
        />
    );
};

interface Screen2Props {
    initialConfig: AppConfig;
    backendValidationErrors: ValidationError[];
    embeddedDefaults?: Record<string, EmbeddedBattleServerDefaults | undefined> | undefined;
    fileName: string;
    isNew: boolean;
    // The document this editor holds: config.toml (main) or one
    // config.<game>.toml. Only one document is edited at a time.
    documentKind: 'main' | 'game';
    documentGame?: string;
    suggestedName?: string;
    onSaved: (file: ConfigFile) => void;
    onBack: () => void;
}
export const Screen2_ConfigEditor: React.FC<Screen2Props> = ({
    initialConfig,
    backendValidationErrors,
    embeddedDefaults,
    fileName,
    isNew,
    documentKind,
    documentGame,
    suggestedName,
    onSaved,
    onBack,
}) => {
    // A per-game document holds only its game: the global settings and the
    // other games belong to other files, so they are not shown here at all.
    const isGameDocument = documentKind === 'game';
    const form = useForm<AppConfig>({ mode: 'controlled', initialValues: initialConfig });
    const config = form.values;
    const [authExpanded, authExpandedHandlers] = useDisclosure(false);
    const [multicastExpanded, multicastExpandedHandlers] = useDisclosure(false);
    const [expandedProxyService, setExpandedProxyService] = useState<ProxyServiceKey | null>(null);
    const [exceptionsExpanded, exceptionsExpandedHandlers] = useDisclosure(false);
    const [safeExceptionsExpanded, safeExceptionsExpandedHandlers] = useDisclosure(false); // Multicast sits under the LAN announcement: switching the announcement off
    // takes the whole card away, so its details close instead of staying open
    // behind a row that can no longer be clicked.
    const closeMulticastDetails = multicastExpandedHandlers.close;
    useEffect(() => {
        if (!config.Announcement.Enabled) closeMulticastDetails();
    }, [config.Announcement.Enabled, closeMulticastDetails]);
    const [navbarOpened, navbarHandlers] = useDisclosure(true); // Below the App Shell breakpoint the sidebar becomes an overlay on top of the
    // content instead of a column beside it, so it keeps its own state (closed to
    // begin with) and a surface of its own: transparent, it would let the content
    // show through as it slid over it.
    const [overlayNavbarOpened, overlayNavbarHandlers] = useDisclosure(false);
    const isNarrowWindow = useMediaQuery('(max-width: 47.99375em)'); // Matches the App Shell media query that switches the navbar into an
    // overlay (breakpoint minus a tenth of a pixel).
    const sidebarOpened = isNarrowWindow ? overlayNavbarOpened : navbarOpened;
    const toggleSidebar = isNarrowWindow ? overlayNavbarHandlers.toggle : navbarHandlers.toggle;
    const sidebarWidth = 240;
    const [activeSection, setActiveSection] = useState<SectionKey>(() =>
        isGameDocument && documentGame ? (`game:${documentGame}` as SectionKey) : 'general',
    );
    const activeGame =
        isGameDocument && isGameSection(activeSection)
            ? AVAILABLE_GAMES.find((game) => `game:${game.id}` === activeSection)
            : undefined;
    const selectSection = (section: SectionKey) => {
        setActiveSection(section);
    }; // The file's own validation result seeds the messages shown when it opens;
    // every blur (or committed control) replaces them with the fresh result.
    const [backendIssues] = useState(() => splitIssues(backendValidationErrors));
    const [errors, setErrors] = useState<ValidationErrors>(backendIssues.errors);
    const [warnings, setWarnings] = useState<ValidationErrors>(backendIssues.warnings); // Values that were last validated. They only change when a control loses
    // focus, so neither the field errors nor the general summary react to
    // every keystroke.
    const [validationValues, setValidationValues] = useState<AppConfig>(initialConfig); // Validation rules live in Go (ConfigService.ValidateConfiguration). The
    // frontend only asks Go to evaluate them and renders the resulting errors.
    // The document was already validated when it opened. The reference to the
    // values keeps that first pass from asking Go the same question again, even
    // when development mode mounts the effect twice.
    const validatedValues = useRef(initialConfig);
    useEffect(() => {
        if (validationValues === validatedValues.current) return;
        validatedValues.current = validationValues;
        let cancelled = false;
        ConfigService.ValidateConfiguration(toServiceConfiguration(validationValues))
            .then((result) => {
                if (cancelled) return;
                const issues = splitIssues(result);
                setErrors(issues.errors);
                setWarnings(issues.warnings);
            })
            .catch(() => {
                // Keep the last known errors if validation cannot be reached.
            });
        return () => {
            cancelled = true;
        };
    }, [validationValues]); // Blur is the moment a value is considered finished, and the same request
    // is made by the actions that edit a list as a whole. The timeout lets the
    // control's own blur handling settle first (NumberInput clamps on blur),
    // so the values that reach Go are the ones the control shows.
    const latestValues = useRef(form.values);
    latestValues.current = form.values;
    const requestValidation = () => {
        window.setTimeout(() => setValidationValues(latestValues.current), 0);
    }; // Save, though, has to know whether the form is valid right now: an invalid
    // value keeps it disabled while it is still being typed, before the blur
    // that brings up the message. This pass runs on a short debounce, and its
    // result is never rendered as an error by itself.
    const [liveIssues, setLiveIssues] = useState(backendIssues); // Values the live result was computed for. The debounce catching up is not
    // an answer yet: until the pass for the values on screen arrives, the last
    // result stays out of the way instead of briefly filtering the messages
    // that are already shown (which reads as the summary flickering).
    const [liveValues, setLiveValues] = useState<AppConfig>(initialConfig);
    const [debouncedValues] = useDebouncedValue(form.values, 200);
    const liveValidatedValues = useRef(initialConfig);
    useEffect(() => {
        if (debouncedValues === liveValidatedValues.current) return;
        liveValidatedValues.current = debouncedValues;
        let cancelled = false;
        ConfigService.ValidateConfiguration(toServiceConfiguration(debouncedValues))
            .then((result) => {
                if (cancelled) return;
                setLiveIssues(splitIssues(result));
                setLiveValues(debouncedValues);
            })
            .catch(() => {
                // Keep the last known state if validation cannot be reached.
            });
        return () => {
            cancelled = true;
        };
    }, [debouncedValues]); // Controls that commit a value by themselves (a switch, a radio) have no blur
    // of their own, so they ask for validation as soon as they change; only text
    // typed inside a field waits until it is left.
    const commitProps = <Props extends { onChange?: (value: any) => void }>(props: Props): Props => ({
        ...props,
        onChange: (value: any) => {
            props.onChange?.(value);
            requestValidation();
        },
    });
    // Toggle state as the form holds it, with the change marked as finished:
    // CheckboxSettingCard renders the control and validates through `onCommit`.
    const toggleProps = (path: string) => {
        const props = form.getInputProps(path, { type: 'checkbox' });
        return {
            checked: Boolean(props.checked),
            onChange: (checked: boolean) => props.onChange(checked),
            onCommit: requestValidation,
        };
    }; // While the live pass reflects the values as they are right now, it also
    // decides which messages stay: one goes away as soon as its field is fine
    // again, without waiting for another blur. A message never *appears* this
    // way, only disappears, so nothing shows up mid-typing.
    const liveIsCurrent = liveValues === form.values;
    const allErrors = currentMessages(errors, liveIssues.errors, liveIsCurrent);
    const allWarnings = currentMessages(warnings, liveIssues.warnings, liveIsCurrent);
    const errorEntries = Object.entries(allErrors);
    const warningEntries = Object.entries(allWarnings);
    // Save follows the live pass: the messages above are a snapshot taken when a
    // control was left, so a value typed right now is not in it yet. Warnings are
    // advisories and never block saving.
    const hasErrors = Object.keys(liveIssues.errors).length > 0;
    const handleHostChange = (list: 'Modern' | 'Legacy', index: number, value: string) => {
        form.setFieldValue(`Hosts.${list}.${index}`, value);
    }; // Adding and removing a host change the shape of the list, which is not
    // something that produces a blur: they count as finished edits themselves.
    const handleAddHost = (list: 'Modern' | 'Legacy') => {
        const hosts = form.values.Hosts[list] ?? [];
        form.setFieldValue(`Hosts.${list}`, [...hosts, '0.0.0.0']);
        requestValidation();
    };
    const handleRemoveHost = (list: 'Modern' | 'Legacy', index: number) => {
        const hosts = [...(form.values.Hosts[list] ?? [])];
        hosts.splice(index, 1);
        form.setFieldValue(`Hosts.${list}`, hosts);
        requestValidation();
    };
    const handlePortChange = (value: string | number) => {
        const port = typeof value === 'string' ? Number.parseInt(value, 10) : value;
        if (Number.isNaN(port)) return;
        form.setFieldValue('Announcement.Port', port);
    };
    const showSuccessToast = (message: string) => {
        notifications.show({ message, color: 'accent', icon: <IconCircleCheck size={20} />, autoClose: 4000 });
    };
    const showErrorToast = (message: string) => {
        notifications.show({ message, color: 'red', icon: <IconAlertTriangle size={20} />, autoClose: 6000 });
    };
    // The webview has no window.confirm (the native prompt is never shown, so
    // it always answers "no"): overwriting a file is confirmed with the app's
    // own dialog. The promise keeps the save code reading top to bottom.
    const [confirmRequest, setConfirmRequest] = useState<{ message: string; resolve: (ok: boolean) => void } | null>(
        null,
    );
    // A save reads and rewrites the whole document: the overlay covers the
    // window while it happens instead of leaving the form looking frozen.
    const [busyLabel, setBusyLabel] = useState<string | null>(null);
    const askConfirmation = (message: string) =>
        new Promise<boolean>((resolve) => setConfirmRequest({ message, resolve }));
    const answerConfirmation = (confirmed: boolean) => {
        confirmRequest?.resolve(confirmed);
        setConfirmRequest(null);
    };
    // The file this document will be written to, when it is already known:
    // a game document opened from config.toml knows its sibling path even
    // before it exists.
    const knownDestination = isNew ? fileName : '';
    const needsDestination = isNew && !knownDestination;
    const gameDocument = isGameDocument ? documentGame : undefined;
    // The game is passed explicitly, so a document keeps its game when neither
    // its current file nor a new destination follows the config.<game>.toml
    // convention.
    const createAt = (destination: string, overwrite: boolean) => {
        const configuration = toServiceConfiguration(form.values);
        return gameDocument
            ? ConfigService.SaveGameConfigurationAs('', destination, gameDocument, configuration, overwrite)
            : ConfigService.CreateConfigFile(destination, configuration, overwrite);
    };
    const saveAsAt = (destination: string, overwrite: boolean) => {
        const configuration = toServiceConfiguration(form.values);
        return gameDocument
            ? ConfigService.SaveGameConfigurationAs(fileName, destination, gameDocument, configuration, overwrite)
            : ConfigService.SaveConfigurationAs(fileName, destination, configuration, overwrite);
    };
    const handleSave = async () => {
        if (hasErrors) return;
        setBusyLabel('Saving configuration…');
        try {
            if (!isNew) {
                if (gameDocument) {
                    await ConfigService.SaveGameConfiguration(
                        fileName,
                        gameDocument,
                        toServiceConfiguration(form.values),
                    );
                } else {
                    await ConfigService.SaveConfiguration(fileName, toServiceConfiguration(form.values));
                }
                showSuccessToast('Configuration saved successfully.');
                return;
            }
            const destination =
                knownDestination ||
                (await ConfigService.SelectConfigSaveAsDestination(suggestedName || 'config.toml'));
            if (!destination) return;
            try {
                const created = await createAt(destination, false);
                if (!created) throw new Error('The created configuration was not returned.');
                onSaved(created);
                showSuccessToast('Configuration created successfully.');
            } catch (error) {
                if (!errorMessage(error).includes('confirmation required')) throw error;
                // Declining the overwrite is a decision, not a failure.
                if (!(await askConfirmation('The selected file already exists. Overwrite it?'))) return;
                const created = await createAt(destination, true);
                if (!created) throw new Error('The overwritten configuration was not returned.');
                onSaved(created);
                showSuccessToast('Configuration overwritten successfully.');
            }
        } catch (error) {
            showErrorToast(`Error saving configuration: ${errorMessage(error)}`);
        } finally {
            setBusyLabel(null);
        }
    };
    const handleSaveAs = async () => {
        if (hasErrors) return;
        setBusyLabel('Saving configuration…');
        try {
            const destination = await ConfigService.SelectConfigSaveAsDestination(fileName);
            if (!destination) return;
            try {
                const saved = await saveAsAt(destination, false);
                if (!saved) throw new Error('The saved configuration was not returned.');
                onSaved(saved);
                showSuccessToast('Configuration saved successfully to the new location.');
            } catch (error) {
                if (!errorMessage(error).includes('confirmation required')) throw error;
                // Declining the overwrite is a decision, not a failure.
                if (!(await askConfirmation('The selected file already exists. Overwrite it?'))) return;
                const saved = await saveAsAt(destination, true);
                if (!saved) throw new Error('The overwritten configuration was not returned.');
                onSaved(saved);
                showSuccessToast('Configuration overwritten successfully.');
            }
        } catch (error) {
            showErrorToast(`Error saving configuration: ${errorMessage(error)}`);
        } finally {
            setBusyLabel(null);
        }
    };
    const authLabel = AUTH_OPTIONS.find((option) => option.value === config.Authentication)?.label ?? 'Disabled';
    const section = sectionInfo(activeSection);
    // A game document has one page, so its header names that page instead of
    // repeating the game: the game is identified by the window title and the
    // file at the foot of the rail.
    const headerSection = isGameDocument
        ? { title: 'Battle servers', subtitle: 'Battle servers and the embedded battle server for this game.' }
        : section;
    // A per-game document carries only that game: the global pages belong to
    // config.toml, which is a document of its own.
    const navItems: Array<{ key: StaticSectionKey; label: string; icon: React.ReactNode }> = isGameDocument
        ? []
        : [
              { key: 'general', label: 'General', icon: <IconSettings size={18} stroke={1.6} /> },
              { key: 'internet', label: 'Internet', icon: <IconWorld size={18} stroke={1.6} /> },
              { key: 'hosts', label: 'Listeners', icon: <IconNetwork size={18} stroke={1.6} /> },
              { key: 'announcement', label: 'Announcement', icon: <IconSpeakerphone size={18} stroke={1.6} /> },
              { key: 'api', label: 'API', icon: <IconApi size={18} stroke={1.6} /> },
              { key: 'replays', label: 'Replays', icon: <IconMovie size={18} stroke={1.6} /> },
              { key: 'sign', label: 'Sign', icon: <IconSignature size={18} stroke={1.6} /> },
              { key: 'safe', label: 'Safe', icon: <IconShieldCheck size={18} stroke={1.6} /> },
              { key: 'progression', label: 'Progression', icon: <IconTrendingUp size={18} stroke={1.6} /> },
          ];
    // A page whose whole feature hangs on one switch carries it next to the
    // title, the way a game page carries the game's, so the page itself only
    // lists the settings that switch turns on.
    const headerToggle = (() => {
        switch (activeSection) {
            case 'announcement':
                return { ...toggleProps('Announcement.Enabled'), ariaLabel: 'LAN announcement' };
            case 'api':
                return { ...toggleProps('Api.Enabled'), ariaLabel: 'Age of Empires API' };
            case 'replays':
                return { ...toggleProps('Replays.Enabled'), ariaLabel: 'Replay uploads' };
            case 'progression':
                return { ...toggleProps('Progression.Enabled'), ariaLabel: 'Persistent progression' };
            default:
                return null;
        }
    })(); // WinUI 3 navigation items: rounded rows inset from the pane edges, with
    // a subtle highlight on hover and when selected instead of an accent
    // fill. The states cannot go through the styles prop (it only supports
    // flat properties), so they live in this small stylesheet.
    const renderStaticNavItem = (item: { key: StaticSectionKey; label: string; icon: React.ReactNode }) => (
        <NavLink
            key={item.key}
            label={item.label}
            leftSection={item.icon}
            active={activeSection === item.key}
            onClick={() => selectSection(item.key)}
            className={WINUI_NAV_ITEM_CLASS}
            styles={WINUI_NAV_ITEM_STYLES}
        />
    );
    return (
        <AppShell
            header={{ height: 64 }}
            navbar={{
                width: sidebarWidth,
                breakpoint: 'sm',
                collapsed: { mobile: !overlayNavbarOpened, desktop: !navbarOpened },
            }}
            padding="lg" // The window must not scroll as a whole (see AppShell.Main below), so
            // the shell keeps clear of the fixed header with padding: a margin
            // here would collapse out of the shell and leave the window
            // scrollable by exactly the header's height.
            style={{ paddingTop: 'var(--app-shell-header-offset, 0rem)' }}
        >
            <AppShell.Header>
                <Group h="100%" px="md" justify="space-between" wrap="nowrap" gap="md">
                    <Group gap="md" wrap="nowrap" style={{ flex: 1, minWidth: 0 }}>
                        <Burger
                            opened={sidebarOpened}
                            onClick={toggleSidebar}
                            size="sm"
                            aria-label={sidebarOpened ? 'Hide sidebar' : 'Show sidebar'}
                        />
                        <Box style={{ minWidth: 0 }}>
                            <Text className="app-page-title">{headerSection.title}</Text>
                            <Text size="xs" c="dimmed" truncate>
                                {headerSection.subtitle}
                            </Text>
                        </Box>
                    </Group>
                    <Group gap="md" wrap="nowrap">
                        {headerToggle && (
                            <WinUICheckbox
                                checked={headerToggle.checked}
                                onChange={(checked) => {
                                    headerToggle.onChange(checked);
                                    requestValidation();
                                }}
                                label={headerToggle.checked ? 'Enabled' : 'Disabled'}
                                ariaLabel={headerToggle.ariaLabel}
                            />
                        )}
                        <Button.Group>
                            <Button
                                leftSection={<IconDeviceFloppy size={16} />}
                                onClick={handleSave}
                                disabled={hasErrors}
                            >
                                {/* A new document with no path yet asks for the
                                    destination, so the button says what it will
                                    do. One that already knows where it goes (a
                                    game document next to config.toml) just
                                    creates that file. */}
                                {needsDestination ? 'Save as…' : 'Save'}
                            </Button>
                            {!isNew && (
                                <Menu position="bottom-end" width={190}>
                                    <Menu.Target>
                                        <Button px={8} aria-label="More save options" disabled={hasErrors}>
                                            <IconChevronDown size={16} />
                                        </Button>
                                    </Menu.Target>
                                    <Menu.Dropdown>
                                        <Menu.Item leftSection={<IconDeviceFloppy size={16} />} onClick={handleSaveAs}>
                                            Save as…
                                        </Menu.Item>
                                    </Menu.Dropdown>
                                </Menu>
                            )}
                        </Button.Group>
                    </Group>
                </Group>
            </AppShell.Header>
            <AppShell.Navbar
                style={
                    isNarrowWindow
                        ? {
                              // As an overlay the sidebar lies on top of the
                              // content, so it cannot be transparent like it is
                              // beside it, and Mantine gives an overlay navbar
                              // the whole window width: a 240 px acrylic pane,
                              // like the one a Windows 11 app slides in, with a
                              // frosted fill that blurs what is behind.
                              width: sidebarWidth,
                              background: 'color-mix(in srgb, var(--mantine-color-default) 90%, transparent)',
                              backdropFilter: 'blur(28px) saturate(150%)',
                              boxShadow: 'var(--mantine-shadow-md)',
                          }
                        : undefined
                }
            >
                <style>{WINUI_NAV_ITEM_CSS}</style>
                <AppShell.Section px={20} pt="sm" pb={2}>
                    <AppBrand product="Server Configurator" />
                </AppShell.Section>
                <AppShell.Section grow component={ScrollArea} px={12} py="sm">
                    {isGameDocument && (
                        <NavLink
                            label="Battle servers"
                            leftSection={<IconNetwork size={18} stroke={1.6} />}
                            active
                            className={WINUI_NAV_ITEM_CLASS}
                            styles={WINUI_NAV_ITEM_STYLES}
                        />
                    )}
                    {navItems.map(renderStaticNavItem)}
                </AppShell.Section>
                <AppShell.Section px={12} py="xs">
                    <Group gap={8} wrap="nowrap">
                        <Box w={8} h={8} bg="teal" style={{ borderRadius: 999, flexShrink: 0 }} />
                        <Text
                            size="xs"
                            c="dimmed"
                            truncate
                            style={{ flex: 1 }}
                            title={fileName || suggestedName}
                        >
                            {fileName.split(/[\\/]/).pop() || suggestedName || 'New configuration'}
                        </Text>
                        <Tooltip label="Open another configuration file" withArrow openDelay={400}>
                            <ActionIcon
                                variant="subtle"
                                size="sm"
                                onClick={onBack}
                                aria-label="Open another configuration file"
                            >
                                <IconFolderOpen size={15} stroke={1.6} />
                            </ActionIcon>
                        </Tooltip>
                    </Group>
                </AppShell.Section>
            </AppShell.Navbar>
            <AppShell.Main // Validation is requested when a control in the content gives
                // up focus (see requestValidation).
                onBlur={requestValidation} // The window itself does not scroll: the content is the scroll
                // area, so it stays clipped below the header instead of sliding
                // behind it (the header is transparent and lets the window
                // backdrop through). The header offset is a padding of the shell
                // (see .app-shell in style.css) and is dropped from the padding
                // here, so the content is not offset twice.
                style={
                    {
                        paddingTop: 'var(--app-shell-padding, 1.5rem)',
                        height: 'calc(100dvh - var(--app-shell-header-offset, 4rem))',
                        minHeight: 0,
                        overflowX: 'hidden',
                        overflowY: 'auto',
                    } as React.CSSProperties
                }
            >
                {/* The window can be far wider than a setting row reads well:
                    the content keeps a desktop-app column, so a card never
                    grows into a full-width strip with its control at the far
                    end. */}
                <Stack gap="md" maw={1080}>
                    {errorEntries.length > 0 && (
                        <IssueSummary
                            tone="error"
                            issues={errorEntries.flatMap(([field, message]) =>
                                message === undefined ? [] : [{ field, message }],
                            )}
                            labelFor={fieldLabel}
                            onSelect={(field) => selectSection(sectionForField(field))}
                        />
                    )}
                    {warningEntries.length > 0 && (
                        <IssueSummary
                            tone="warning"
                            issues={warningEntries.flatMap(([field, message]) =>
                                message === undefined ? [] : [{ field, message }],
                            )}
                            labelFor={fieldLabel}
                            onSelect={(field) => selectSection(sectionForField(field))}
                        />
                    )}
                    {/* SECTION 1: GENERAL */}
                    {activeSection === 'general' && (
                        <Stack gap="sm">
                            <CheckboxSettingCard
                                icon={<IconLogs size={20} stroke={1.6} />}
                                title="Log information"
                                description="Enables logging to terminal and saves data to a file for debugging."
                                ariaLabel="Log information"
                                {...toggleProps('Log')}
                            />
                            <CheckboxSettingCard
                                icon={<IconId size={20} stroke={1.6} />}
                                title="Generate platform user ID"
                                description="Generate a unique ID. Only if multiple users share a launcher. Incompatible with active authentication."
                                error={allErrors.GeneratePlatformUserId}
                                ariaLabel="Generate platform user ID"
                                {...toggleProps('GeneratePlatformUserId')}
                            />
                            <SettingCard
                                icon={<IconShield size={20} stroke={1.6} />}
                                title="Authentication method"
                                description="Define how users are authenticated: required, cached, adaptive, or disabled."
                                value={authLabel}
                                error={allErrors.Authentication}
                                expanded={authExpanded}
                                onToggle={authExpandedHandlers.toggle}
                                details={
                                    <Radio.Group {...commitProps(form.getInputProps('Authentication'))}>
                                        <Stack gap="xs">
                                            {AUTH_OPTIONS.map((option) => (
                                                <Radio
                                                    key={option.value}
                                                    value={option.value}
                                                    label={option.label}
                                                    description={option.description}
                                                />
                                            ))}
                                        </Stack>
                                    </Radio.Group>
                                }
                            />
                        </Stack>
                    )}
                    {/* SECTION 2: INTERNET */}
                    {activeSection === 'internet' && (
                        <Stack gap="sm">
                            <CheckboxSettingCard
                                icon={<IconWorld size={20} stroke={1.6} />}
                                title="Internet access"
                                description="Allow the server to use the Internet: connectivity check, authentication and public IP detection."
                                error={allErrors['Internet.Enabled']}
                                ariaLabel="Internet access"
                                {...toggleProps('Internet.Enabled')}
                            />
                            <AutoManualCard
                                icon={<IconNetwork size={20} stroke={1.6} />}
                                title="Public IP address"
                                description="IPv4 address other networks use to reach this server. Automatic asks api.ipify.org for it."
                                error={allErrors['Internet.IP']}
                                value={config.Internet.IP}
                                onChange={(value) => form.setFieldValue('Internet.IP', value)}
                                onCommit={requestValidation}
                                disabled={!config.Internet.Enabled}
                            >
                                {(manual) => <IPv4Input {...manual} />}
                            </AutoManualCard>
                            <SectionHeading level="section" spaced>
                                Omitted headers
                            </SectionHeading>
                            <Text size="sm" c="dimmed">
                                Request headers removed from the requests the server sends to each official service. Leave
                                empty to send every header.
                            </Text>
                            {PROXY_SERVICES.map((service) => (
                                <OmittedHeadersCard
                                    key={service.key}
                                    service={service.key}
                                    title={service.title}
                                    description={service.description}
                                    headers={config.Proxy?.[service.key]?.OmitHeaders ?? []}
                                    errors={allErrors}
                                    expanded={expandedProxyService === service.key}
                                    disabled={!config.Internet.Enabled}
                                    onToggle={() =>
                                        setExpandedProxyService((current) =>
                                            current === service.key ? null : service.key,
                                        )
                                    }
                                    onChange={(headers) => form.setFieldValue(`Proxy.${service.key}.OmitHeaders`, headers)}
                                    onCommit={requestValidation}
                                />
                            ))}
                        </Stack>
                    )}
                    {/* SECTION 3: LISTENERS */}
                    {activeSection === 'hosts' && (
                        <Stack gap="sm">
                            <InfoBar severity="info">
                                <Text size="sm">
                                    Every listener serves every enabled game. The certificate class only changes what
                                    the address presents: AoE IV and AoM require the regular certificate, while AoE I-III:
                                    DE have always used the self-signed one. A single 0.0.0.0 is a placeholder: the server
                                    keeps only the class the enabled games need, and it cannot serve both classes at once,
                                    so enabling regular and self-signed games together needs a concrete address in one
                                    list.
                                </Text>
                            </InfoBar>
                            <ListenerCard
                                title="Regular certificates"
                                description="CA-signed certificate used by Age of Empires IV and Age of Mythology: Retold."
                                list="Modern"
                                icon={<IconNetwork size={20} stroke={1.6} />}
                                hosts={config.Hosts.Modern}
                                errors={allErrors}
                                warnings={allWarnings}
                                onChange={handleHostChange}
                                onAdd={handleAddHost}
                                onRemove={handleRemoveHost}
                            />
                            <ListenerCard
                                title="Self-signed certificates"
                                description="Self-signed certificate used by Age of Empires I-III: DE."
                                list="Legacy"
                                icon={<IconShield size={20} stroke={1.6} />}
                                hosts={config.Hosts.Legacy}
                                errors={allErrors}
                                warnings={allWarnings}
                                onChange={handleHostChange}
                                onAdd={handleAddHost}
                                onRemove={handleRemoveHost}
                            />
                        </Stack>
                    )}
                    {/* SECTION 4: ONE GAME AT A TIME */}
                    {activeGame && (
                        <Stack gap="sm">
                            <GameSection
                            key={activeGame.id}
                            game={activeGame}
                            config={config}
                            errors={allErrors}
                            warnings={allWarnings}
                            embeddedDefaults={embeddedDefaults?.[activeGame.id]}
                            disabled={!config.Games.Enabled.includes(activeGame.id)}
                            onChangeBattleServers={(gameId, servers) =>
                                form.setFieldValue(`Games.${gameId}.BattleServers`, servers)
                            }
                            onChangeEmbeddedBattleServer={(gameId, embedded) =>
                                form.setFieldValue(`Games.${gameId}.EmbeddedBattleServer`, embedded)
                            }
                            onCommit={requestValidation}
                            />
                        </Stack>
                    )}
                    {/* SECTION 5: ANNOUNCEMENT */}
                    {activeSection === 'announcement' && (
                        <Stack gap="sm">
                            <SettingCard
                                icon={<IconNetwork size={20} stroke={1.6} />}
                                title="Announcement port"
                                description="UDP port for announcing the server to launchers (default: 31978)."
                                error={allErrors['Announcement.Port']}
                                warning={allWarnings['Announcement.Port']}
                                disabled={!config.Announcement.Enabled}
                                control={
                                    <NumberInput
                                        min={1}
                                        max={65535}
                                        clampBehavior="blur"
                                        value={config.Announcement.Port}
                                        onChange={handlePortChange} // The port only means something while the server
                                        // announces itself on the LAN.
                                        disabled={!config.Announcement.Enabled}
                                        aria-label="Announcement port"
                                        w={140}
                                    />
                                }
                            />
                            <SectionHeading spaced>Directed broadcast</SectionHeading>
                            <CheckboxSettingCard
                                icon={<IconAntenna size={20} stroke={1.6} />}
                                title="Broadcast announcements"
                                description="Emit periodic announcements by directed broadcast on every running interface."
                                warning={allWarnings['Announcement.Broadcast']}
                                ariaLabel="Broadcast"
                                {...toggleProps('Announcement.Broadcast')} // Directed broadcast is one way of
                                // announcing: without the plain announcement there is
                                // nothing to send over it.
                                disabled={!config.Announcement.Enabled}
                            />
                            <SectionHeading spaced>Multicast</SectionHeading>
                            <CheckboxSettingCard
                                icon={<IconBroadcast size={20} stroke={1.6} />}
                                title="Multicast announcements"
                                description="Respond to discovery queries and periodic broadcasts at the multicast address."
                                error={allErrors['Announcement.MulticastGroup']}
                                ariaLabel="Multicast"
                                {...toggleProps('Announcement.Multicast')} // Multicast announcements are one way of announcing:
                                // without the plain announcement there is nothing to
                                // send over multicast.
                                disabled={!config.Announcement.Enabled}
                                expanded={multicastExpanded}
                                onToggle={multicastExpandedHandlers.toggle}
                                details={
                                    <SettingCard
                                        variant="inline"
                                        title="Multicast group"
                                        description="IPv4 multicast group for responding to announcements (default: 239.31.97.8; class D range 224.0.0.0 – 239.255.255.255)."
                                        control={
                                            <IPv4Input
                                                onChange={(value) =>
                                                    form.setFieldValue('Announcement.MulticastGroup', value)
                                                }
                                                value={config.Announcement.MulticastGroup} // The group is only used while multicast is on
                                                // (and multicast needs the announcement).
                                                disabled={!config.Announcement.Enabled || !config.Announcement.Multicast}
                                            />
                                        }
                                    />
                                }
                            />
                        </Stack>
                    )}
                    {/* SECTION 6: API */}
                    {activeSection === 'api' && (
                        <Stack gap="sm">
                            <SectionHeading level="section">
                                Custom files
                            </SectionHeading>
                            <CheckboxSettingCard
                                icon={<IconFiles size={20} stroke={1.6} />}
                                title="Custom files"
                                description="Serve the match content endpoints the game uses to exchange savegames and replays."
                                ariaLabel="Custom files"
                                {...toggleProps('CustomFiles.Enabled')}
                            />
                            <AutoManualCard
                                icon={<IconFolder size={20} stroke={1.6} />}
                                title="Storage folder"
                                description="Folder where the files are stored. Defaults to resources/custom-files, relative to the server directory."
                                error={allErrors['CustomFiles.Folder']}
                                value={config.CustomFiles.Folder}
                                onChange={(value) => form.setFieldValue('CustomFiles.Folder', value)}
                                onCommit={requestValidation}
                                disabled={!config.CustomFiles.Enabled}
                            >
                                {(manual) => (
                                    <PathPickerInput
                                        {...manual}
                                        readOnly
                                        picker={() => ConfigService.SelectCustomFilesFolder()}
                                        onSelect={requestValidation}
                                        ariaLabel="Custom files folder"
                                        placeholder="No folder selected"
                                        failureTitle="Folder not selected"
                                    />
                                )}
                            </AutoManualCard>
                            <SettingCard
                                icon={<IconFile size={20} stroke={1.6} />}
                                title="Maximum file size"
                                description="Largest single file accepted, in megabytes or gigabytes (default: 32MB)."
                                error={allErrors['CustomFiles.MaxFileSize']}
                                disabled={!config.CustomFiles.Enabled}
                                control={
                                    <UnitInput
                                        value={config.CustomFiles.MaxFileSize}
                                        onChange={(value) => form.setFieldValue('CustomFiles.MaxFileSize', value)}
                                        units={SIZE_UNITS}
                                        ariaLabel="Maximum file size"
                                        onCommit={requestValidation}
                                        disabled={!config.CustomFiles.Enabled}
                                    />
                                }
                            />
                            <SettingCard
                                icon={<IconDatabase size={20} stroke={1.6} />}
                                title="Total size limit"
                                description="Maximum accumulated size per game. When exceeded, the oldest files are evicted first (default: 256MB)."
                                error={allErrors['CustomFiles.MaxTotalSize']}
                                disabled={!config.CustomFiles.Enabled}
                                control={
                                    <UnitInput
                                        value={config.CustomFiles.MaxTotalSize}
                                        onChange={(value) => form.setFieldValue('CustomFiles.MaxTotalSize', value)}
                                        units={SIZE_UNITS}
                                        ariaLabel="Total size limit"
                                        onCommit={requestValidation}
                                        disabled={!config.CustomFiles.Enabled}
                                    />
                                }
                            />
                            <SettingCard
                                icon={<IconClock size={20} stroke={1.6} />}
                                title="File expiry"
                                description="How long a file is kept since its upload, in hours or days (default: 12h)."
                                error={allErrors['CustomFiles.Expiry']}
                                disabled={!config.CustomFiles.Enabled}
                                control={
                                    <UnitInput
                                        value={config.CustomFiles.Expiry}
                                        onChange={(value) => form.setFieldValue('CustomFiles.Expiry', value)}
                                        units={EXPIRY_UNITS}
                                        ariaLabel="File expiry"
                                        onCommit={requestValidation}
                                        disabled={!config.CustomFiles.Enabled}
                                    />
                                }
                            />
                            <SectionHeading level="section" spaced>
                                Mods
                            </SectionHeading>
                            <CheckboxSettingCard
                                icon={<IconApi size={20} stroke={1.6} />}
                                title="Mods"
                                description="Serve the mods of this server's library instead of proxying them to the official service."
                                ariaLabel="Mods"
                                {...toggleProps('Mods.Enabled')}
                            />
                            <AutoManualCard
                                icon={<IconDatabase size={20} stroke={1.6} />}
                                title="Database file"
                                description="SQLite database of the mods API. Defaults to resources/mods/mods.db, relative to the server directory."
                                error={allErrors['Mods.DBPath']}
                                value={config.Mods.DBPath}
                                onChange={(value) => form.setFieldValue('Mods.DBPath', value)}
                                onCommit={requestValidation}
                                disabled={!config.Mods.Enabled}
                            >
                                {(manual) => (
                                    <PathPickerInput
                                        {...manual}
                                        readOnly
                                        onSelect={requestValidation}
                                        picker={() => ConfigService.SelectModsDatabasePath()}
                                        ariaLabel="Mods database file"
                                        placeholder="No database file selected"
                                        failureTitle="Database file not selected"
                                    />
                                )}
                            </AutoManualCard>
                            <AutoManualCard
                                icon={<IconFolder size={20} stroke={1.6} />}
                                title="Upload folder"
                                description="Folder for the archives and screenshots uploaded to Publish. Defaults to resources/mods/uploads, relative to the server directory."
                                error={allErrors['Mods.UploadDir']}
                                value={config.Mods.UploadDir}
                                onChange={(value) => form.setFieldValue('Mods.UploadDir', value)}
                                onCommit={requestValidation}
                                disabled={!config.Mods.Enabled}
                            >
                                {(manual) => (
                                    <PathPickerInput
                                        {...manual}
                                        readOnly
                                        onSelect={requestValidation}
                                        picker={() => ConfigService.SelectModsUploadFolder()}
                                        ariaLabel="Mods upload folder"
                                        placeholder="No folder selected"
                                        failureTitle="Upload folder not selected"
                                    />
                                )}
                            </AutoManualCard>
                            <SettingCard
                                icon={<IconFile size={20} stroke={1.6} />}
                                title="Maximum request size"
                                description="Largest single mods request, in megabytes or gigabytes. It also raises the body cap the server applies (default: 256MB)."
                                error={allErrors['Mods.MaxUploadSize']}
                                disabled={!config.Mods.Enabled}
                                control={
                                    <UnitInput
                                        value={config.Mods.MaxUploadSize}
                                        onChange={(value) => form.setFieldValue('Mods.MaxUploadSize', value)}
                                        units={SIZE_UNITS}
                                        ariaLabel="Maximum mods request size"
                                        onCommit={requestValidation}
                                        disabled={!config.Mods.Enabled}
                                    />
                                }
                            />
                            <CheckboxSettingCard
                                icon={<IconShield size={20} stroke={1.6} />}
                                title="Require authentication to read"
                                description="Reject read requests without credentials. Off keeps the endpoints the specification declares anonymous."
                                error={allErrors['Mods.RequireAuthForRead']}
                                ariaLabel="Require authentication to read"
                                {...toggleProps('Mods.RequireAuthForRead')}
                                disabled={!config.Mods.Enabled}
                            />
                        </Stack>
                    )}
                    {/* SECTION 7: REPLAYS */}
                    {activeSection === 'replays' && (
                        <Stack gap="sm">
                            <SettingCard
                                icon={<IconFile size={20} stroke={1.6} />}
                                title="Maximum replay size"
                                description="Largest single replay file accepted, in megabytes or gigabytes (default: 32MB)."
                                error={allErrors['Replays.MaxFileSize']}
                                disabled={!config.Replays.Enabled}
                                control={
                                    <UnitInput
                                        value={config.Replays.MaxFileSize}
                                        onChange={(value) => form.setFieldValue('Replays.MaxFileSize', value)}
                                        units={SIZE_UNITS}
                                        ariaLabel="Maximum replay size"
                                        onCommit={requestValidation}
                                        disabled={!config.Replays.Enabled}
                                    />
                                }
                            />
                            <SettingCard
                                icon={<IconDatabase size={20} stroke={1.6} />}
                                title="Total size limit"
                                description="Maximum accumulated size per game. When exceeded, the oldest replays are evicted first (default: 1GB)."
                                error={allErrors['Replays.MaxTotalSize']}
                                disabled={!config.Replays.Enabled}
                                control={
                                    <UnitInput
                                        value={config.Replays.MaxTotalSize}
                                        onChange={(value) => form.setFieldValue('Replays.MaxTotalSize', value)}
                                        units={SIZE_UNITS}
                                        ariaLabel="Replay total size limit"
                                        onCommit={requestValidation}
                                        disabled={!config.Replays.Enabled}
                                    />
                                }
                            />
                            <SettingCard
                                icon={<IconClock size={20} stroke={1.6} />}
                                title="Replay expiry"
                                description="How long a replay is kept since its last write, in hours or days. Leave -1s to keep them forever (default: -1s)."
                                error={allErrors['Replays.Expiry']}
                                disabled={!config.Replays.Enabled}
                                control={
                                    <UnitInput
                                        value={config.Replays.Expiry}
                                        onChange={(value) => form.setFieldValue('Replays.Expiry', value)}
                                        units={EXPIRY_UNITS}
                                        ariaLabel="Replay expiry"
                                        onCommit={requestValidation}
                                        disabled={!config.Replays.Enabled}
                                    />
                                }
                            />
                        </Stack>
                    )}
                    {/* SECTION 8: SIGN */}
                    {activeSection === 'sign' && (
                        <Stack gap="sm">
                            <CheckboxSettingCard
                                icon={<IconSignature size={20} stroke={1.6} />}
                                title="Sign catalogues"
                                description="Sign the catalogues with this server's key instead of the captured signatures, for every user. Only for clients that trust this server's signing key."
                                error={allErrors['Sign.Enabled']}
                                ariaLabel="Sign catalogues"
                                {...toggleProps('Sign.Enabled')}
                            />
                            <PlatformUserIdExceptionsCard
                                ids={config.Sign.PlatformUserIdExceptions ?? []}
                                description={
                                    config.Sign.Enabled
                                        ? 'Users listed here keep the captured signatures. One ID per line.'
                                        : 'Users listed here get this server’s signatures while everyone else keeps the captured ones. One ID per line.'
                                }
                                error={allErrors['Sign.PlatformUserIdExceptions']}
                                expanded={exceptionsExpanded}
                                onToggle={exceptionsExpandedHandlers.toggle}
                                onChange={(ids) => form.setFieldValue('Sign.PlatformUserIdExceptions', ids)}
                                onCommit={requestValidation}
                            />
                        </Stack>
                    )}
                    {/* SECTION 9: SAFE */}
                    {activeSection === 'safe' && (
                        <Stack gap="sm">
                            <SettingCard
                                icon={<IconShieldCheck size={20} stroke={1.6} />}
                                title="Safe mode"
                                description="Withhold achievements, challenge progress and avatar-stat writes from sessions that would sync them to Xbox. Automatic applies only to official sessions; Always and Never override that."
                                error={allErrors['Safe.Enabled']}
                                control={
                                    <Select
                                        value={config.Safe.Enabled}
                                        onChange={(value) => {
                                            if (!value) return;
                                            form.setFieldValue('Safe.Enabled', value as AppConfig['Safe']['Enabled']);
                                            requestValidation();
                                        }}
                                        data={[
                                            { value: 'auto', label: 'Automatic' },
                                            { value: 'true', label: 'Always' },
                                            { value: 'false', label: 'Never' },
                                        ]}
                                        allowDeselect={false}
                                        aria-label="Safe mode"
                                        w={170}
                                    />
                                }
                            />
                            <PlatformUserIdExceptionsCard
                                ids={config.Safe.PlatformUserIdExceptions ?? []}
                                description="Users listed here invert the mode above, exactly as in Sign. One platform user ID per line."
                                error={allErrors['Safe.PlatformUserIdExceptions']}
                                expanded={safeExceptionsExpanded}
                                onToggle={safeExceptionsExpandedHandlers.toggle}
                                onChange={(ids) => form.setFieldValue('Safe.PlatformUserIdExceptions', ids)}
                                onCommit={requestValidation}
                            />
                        </Stack>
                    )}
                    {/* SECTION 10: PROGRESSION */}
                    {activeSection === 'progression' && (
                        <Stack gap="sm">
                            <CheckboxSettingCard
                                icon={<IconTrendingUp size={20} stroke={1.6} />}
                                title="XP and levels"
                                description="Server-authoritative profile XP and level progression from finalized matches."
                                error={allErrors['Progression.XP']}
                                ariaLabel="XP and levels"
                                {...toggleProps('Progression.XP')}
                                disabled={!config.Progression.Enabled}
                            />
                            <CheckboxSettingCard
                                icon={<IconTrendingUp size={20} stroke={1.6} />}
                                title="Rated ratings and seasons"
                                description="Allow new rated ELO/MMR, placement and season changes. Match history is still stored when this is off."
                                error={allErrors['Progression.Ratings']}
                                ariaLabel="Rated ratings and seasons"
                                {...toggleProps('Progression.Ratings')}
                                disabled={!config.Progression.Enabled}
                            />
                            <CheckboxSettingCard
                                icon={<IconTrendingUp size={20} stroke={1.6} />}
                                title="Achievements"
                                description="Persist server-validated achievement eligibility and earned timestamps."
                                error={allErrors['Progression.Achievements']}
                                ariaLabel="Achievements"
                                {...toggleProps('Progression.Achievements')}
                                disabled={!config.Progression.Enabled}
                            />
                            <CheckboxSettingCard
                                icon={<IconTrendingUp size={20} stroke={1.6} />}
                                title="Challenges"
                                description="Persist pending challenge progress and completion from trusted match activity."
                                error={allErrors['Progression.Challenges']}
                                ariaLabel="Challenges"
                                {...toggleProps('Progression.Challenges')}
                                disabled={!config.Progression.Enabled}
                            />
                            <CheckboxSettingCard
                                icon={<IconTrendingUp size={20} stroke={1.6} />}
                                title="Items"
                                description="Persist RelicLink item ownership and the /game plus /community inventory projections."
                                error={allErrors['Progression.Items']}
                                ariaLabel="Items"
                                {...toggleProps('Progression.Items')}
                                disabled={!config.Progression.Enabled}
                            />
                            <CheckboxSettingCard
                                icon={<IconTrendingUp size={20} stroke={1.6} />}
                                title="Currency"
                                description="Persist RelicLink reward currencies. AoM Gauntlet Favour stays under PlayFabGauntlet."
                                error={allErrors['Progression.Currency']}
                                ariaLabel="Currency"
                                {...toggleProps('Progression.Currency')}
                                disabled={!config.Progression.Enabled}
                            />
                            <CheckboxSettingCard
                                icon={<IconTrendingUp size={20} stroke={1.6} />}
                                title="Avatar stats"
                                description="Derive lifetime and match avatar stats from trusted match reports."
                                error={allErrors['Progression.AvatarStats']}
                                ariaLabel="Avatar stats"
                                {...toggleProps('Progression.AvatarStats')}
                                disabled={!config.Progression.Enabled}
                            />
                            <CheckboxSettingCard
                                icon={<IconTrendingUp size={20} stroke={1.6} />}
                                title="AoM story missions"
                                description="Persist Season0 story-mission state, difficulty completion and mission rewards."
                                error={allErrors['Progression.PlayFabStory']}
                                ariaLabel="AoM story missions"
                                {...toggleProps('Progression.PlayFabStory')}
                                disabled={!config.Progression.Enabled}
                            />
                            <CheckboxSettingCard
                                icon={<IconTrendingUp size={20} stroke={1.6} />}
                                title="AoM daily missions"
                                description="Persist DailySkirmishPlus reward transactions. Daily read models remain evidence-gated."
                                error={allErrors['Progression.PlayFabDaily']}
                                ariaLabel="AoM daily missions"
                                {...toggleProps('Progression.PlayFabDaily')}
                                disabled={!config.Progression.Enabled}
                            />
                            <CheckboxSettingCard
                                icon={<IconTrendingUp size={20} stroke={1.6} />}
                                title="AoM Gauntlet"
                                description="Persist labyrinth/run state, lives, mission completion and Gauntlet reward stats."
                                error={allErrors['Progression.PlayFabGauntlet']}
                                ariaLabel="AoM Gauntlet"
                                {...toggleProps('Progression.PlayFabGauntlet')}
                                disabled={!config.Progression.Enabled}
                            />
                            <CheckboxSettingCard
                                icon={<IconTrendingUp size={20} stroke={1.6} />}
                                title="AoM inventory"
                                description="Persist per-user PlayFab item/blessing ownership and its inventory projection."
                                error={allErrors['Progression.PlayFabInventory']}
                                ariaLabel="AoM inventory"
                                {...toggleProps('Progression.PlayFabInventory')}
                                disabled={!config.Progression.Enabled}
                            />
                            <CheckboxSettingCard
                                icon={<IconTrendingUp size={20} stroke={1.6} />}
                                title="AoM punch card"
                                description="Persist PunchCard holes and dates for AoM progression."
                                error={allErrors['Progression.PlayFabPunchCard']}
                                ariaLabel="AoM punch card"
                                {...toggleProps('Progression.PlayFabPunchCard')}
                                disabled={!config.Progression.Enabled}
                            />
                        </Stack>
                    )}
                </Stack>
            </AppShell.Main>
            <LoadingOverlay opened={busyLabel !== null} label={busyLabel ?? undefined} />
            <Modal
                opened={confirmRequest !== null}
                onClose={() => answerConfirmation(false)}
                title="Overwrite file"
                centered
                radius="md"
                overlayProps={{ backgroundOpacity: 0.45, blur: 3 }}
                classNames={{
                    content: 'app-modal-content',
                    header: 'app-modal-header',
                    title: 'app-modal-title',
                }}
            >
                <Stack gap="md">
                    <Text size="sm">{confirmRequest?.message}</Text>
                    <Group justify="flex-end" gap="sm">
                        <Button variant="default" onClick={() => answerConfirmation(false)}>
                            Cancel
                        </Button>
                        <Button onClick={() => answerConfirmation(true)}>Overwrite</Button>
                    </Group>
                </Stack>
            </Modal>
        </AppShell>
    );
};
