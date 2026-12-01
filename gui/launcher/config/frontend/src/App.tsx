import { useEffect, useMemo, useRef, useState } from 'react'
import {
  ActionIcon,
  AppShell,
  Badge,
  Box,
  Burger,
  Button,
  Center,
  Code,
  Group,
  Loader,
  Menu,
  Modal,
  NavLink,
  Paper,
  ScrollArea,
  Stack,
  Text,
  Title,
  Tooltip,
} from '@mantine/core'
import { useDisclosure, useMediaQuery } from '@mantine/hooks'
import { notifications } from '@mantine/notifications'
import {
  IconCertificate,
  IconChevronDown,
  IconDeviceFloppy,
  IconDeviceGamepad2,
  IconFilePlus,
  IconFileText,
  IconFileUpload,
  IconFolderOpen,
  IconFolders,
  IconNetwork,
  IconServer,
  IconSettings,
  IconSpeakerphone,
  IconTerminal2,
} from '@tabler/icons-react'
import { Events } from '@wailsio/runtime'
import {
  AppBrand,
  InfoBar,
  IssueSummary,
  LoadingOverlay,
  WINUI_NAV_ITEM_CLASS,
  WINUI_NAV_ITEM_CSS,
  WINUI_NAV_ITEM_STYLES,
} from '@ageserver/ui'
import { ConfigService, SystemService } from '../bindings/github.com/luskaner/ageServer/gui/launcher/config'
import { HighlightedFieldContext } from './components/Fields'
import { GlobalPage, type GlobalSection } from './pages/GlobalPage'
import { GamePage, type GameSection } from './pages/GamePage'
import type { Document, GameForm, Info, MainForm, ValidationError } from './types'
import { normalizeGame, normalizeMain } from './types'

const GLOBAL_NAV_ITEMS = [
  {
    key: 'general',
    label: 'General',
    icon: <IconSettings size={18} stroke={1.6} />,
  },
  {
    key: 'server',
    label: 'Server',
    icon: <IconNetwork size={18} stroke={1.6} />,
  },
  {
    key: 'announcement',
    label: 'Announcement',
    icon: <IconSpeakerphone size={18} stroke={1.6} />,
  },
  {
    key: 'programs',
    label: 'Server programs',
    icon: <IconTerminal2 size={18} stroke={1.6} />,
  },
  {
    key: 'manager',
    label: 'Battle server manager',
    icon: <IconServer size={18} stroke={1.6} />,
  },
] as const

const GAME_NAV_ITEMS = [
  {
    key: 'commands',
    label: 'Commands',
    icon: <IconTerminal2 size={18} stroke={1.6} />,
  },
  {
    key: 'client',
    label: 'Game client',
    icon: <IconDeviceGamepad2 size={18} stroke={1.6} />,
  },
  {
    key: 'certificates',
    label: 'Certificates',
    icon: <IconCertificate size={18} stroke={1.6} />,
  },
  {
    key: 'isolation',
    label: 'Isolation',
    icon: <IconFolders size={18} stroke={1.6} />,
  },
] as const

const GAME_SECTION_INFO: Record<
  GameSection,
  { title: string; subtitle: string; noStoreSubtitle?: string }
> = {
  commands: {
    title: 'Commands',
    subtitle: 'Commands that run around the launch.',
  },
  client: {
    title: 'Game client',
    subtitle: 'The game launcher and where the game is installed.',
    noStoreSubtitle: 'The game launcher.',
  },
  certificates: {
    title: 'Certificates',
    subtitle: 'The server certificate this game trusts from its own store.',
  },
  isolation: {
    title: 'Isolation',
    subtitle: 'How isolated data is kept per launcher and game.',
  },
}

const GLOBAL_SECTION_INFO: Record<GlobalSection, { title: string; subtitle: string }> = {
  general: {
    title: 'General',
    subtitle: 'How the launcher behaves before and after a game starts.',
  },
  server: {
    title: 'Server',
    subtitle: 'When and where the launcher starts or finds an ageServer.',
  },
  announcement: {
    title: 'Announcement',
    subtitle: 'How the launcher and its battle server are announced on the LAN.',
  },
  programs: {
    title: 'Server programs',
    subtitle: 'The server, its arguments and how it announces itself.',
  },
  manager: {
    title: 'Battle server manager',
    subtitle: 'Starts a battle server when the selected game needs one.',
  },
}

const DIALOG_CLASS_NAMES = {
  content: 'app-modal-content',
  header: 'app-modal-header',
  title: 'app-modal-title',
}
const DIALOG_OVERLAY_PROPS = { backgroundOpacity: 0.6, blur: 2 }

function failureText(failure: unknown): string {
  if (failure instanceof Error) return failure.message
  return String(failure)
}

function isGameTemplate(path: string): boolean {
  return path.split(/[\\/]/).pop()?.toLowerCase() === 'config.game.toml'
}

function isIdentifiedConfigPath(path: string, games: Info[]): boolean {
  const base = path.split(/[\\/]/).pop()?.toLowerCase() ?? ''
  if (base === 'config.toml' || base === 'config.game.toml') return true
  const gameID = configGameID(path)
  // The listener that handles a drop can run before the catalog has loaded.
  // A name shaped like a game document is left to Go, which knows the catalog
  // and validates the identifier, instead of asking which game it belongs to.
  if (!gameID) return false
  if (games.length === 0) return true
  return games.some((entry) => entry.id.toLowerCase() === gameID)
}

/** The game identifier a `config.<game>.toml` name carries, if any. */
function configGameID(path: string): string | null {
  const base = path.split(/[\\/]/).pop()?.toLowerCase() ?? ''
  const match = /^config\.(.+)\.toml$/.exec(base)
  return match?.[1] ?? null
}

// The titles the pages give these settings. A validation summary cannot read
// them from the page that is not painted, so the ones a message can point at
// are also named here; the fallback below covers anything else.
const ISSUE_LABELS: Record<string, string> = {
  'Config.CanAddHost': 'Add a local DNS entry',
  'Config.Log': 'Log more information',
  'Config.CanUseInternet': 'Allow internet lookups',
  'Config.Certificate.CanTrustInPc': 'Trust the server certificate on this PC',
  'Config.Certificate.CanTrustInGame': 'Trust the certificate in the game',
  'Config.CanBroadcastBattleServer': 'Broadcast the battle server',
  'Server.Start': 'Start the server',
  'Server.Stop': 'Stop the server',
  'Server.Host': 'Server host',
  'Server.Games': 'Games to serve',
  'Server.SingleAutoSelect': 'Auto-select a single discovered server',
  'Server.StartWithoutConfirmation': 'Start without confirmation',
  'Server.AnnouncePorts': 'Announce ports',
  'Server.AnnounceMulticastGroups': 'Multicast groups',
  'Server.Executable': 'Server executable',
  'Server.ExecutableArgs': 'Server arguments',
  'Server.Api.Host': 'API host',
  'Server.BattleServerManager.Run': 'When to run the manager',
  'Server.BattleServerManager.Executable': 'Manager executable',
  'Server.BattleServerManager.ExecutableArgs': 'Manager arguments',
  'Config.SetupCommand': 'Setup command',
  'Config.RevertCommand': 'Revert command',
  'Client.Executable': 'Client executable',
  'Client.ExecutableArgs': 'Client arguments',
  'Client.Path': 'Game installation path',
  'Client.Isolation.Metadata': 'Isolate metadata',
  'Client.Isolation.Profiles': 'Isolate profiles',
  'Client.Isolation.Path': 'Isolation path',
}

/** A readable name for the setting a validation issue points at. */
function issueLabel(field: string): string {
  const known = ISSUE_LABELS[field]
  if (known) return known
  const parts = field.split('.').filter((part) => !/^\d+$/.test(part))
  const name = parts[parts.length - 1] ?? field
  const spaced = name.replace(/([a-z0-9])([A-Z])/g, '$1 $2').replace(/[_-]+/g, ' ')
  return spaced.charAt(0).toUpperCase() + spaced.slice(1)
}

/** The section that holds a global setting named by a launcher failure. */
function globalSectionForField(field: string): GlobalSection {
  if (field === 'Server.Executable' || field === 'Server.ExecutableArgs') return 'programs'
  if (field === 'Server.AnnouncePorts' || field === 'Server.AnnounceMulticastGroups') return 'announcement'
  if (field === 'Config.CanBroadcastBattleServer') return 'announcement'
  if (field === 'Server.Api.Host') return 'programs'
  if (field.startsWith('Server.BattleServerManager.')) return 'manager'
  if (field.startsWith('Server.')) return 'server'
  return 'general'
}

/** The section that holds a per-game setting named by a launcher failure. */
function gameSectionForField(field: string): GameSection {
  if (field.startsWith('Client.Isolation.')) return 'isolation'
  if (field.startsWith('Client.')) return 'client'
  if (field.startsWith('Config.Certificate.')) return 'certificates'
  return 'commands'
}

export default function App() {
  const [games, setGames] = useState<Info[]>([])
  // The drop listener outlives the render that registered it: it reads the
  // catalog through this ref so a document dropped after the first render is
  // still matched against the games Go knows.
  const gamesRef = useRef<Info[]>([])
  const [document, setDocument] = useState<Document | null>(null)
  const [globalSection, setGlobalSection] = useState<GlobalSection>('general')
  const [gameSection, setGameSection] = useState<GameSection>('commands')
  const [main, setMain] = useState<MainForm | null>(null)
  const [game, setGame] = useState<GameForm | null>(null)
  const [initial, setInitial] = useState('')
  const [issues, setIssues] = useState<ValidationError[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [gameTemplate, setGameTemplate] = useState<string | null>(null)
  const [pendingGamePath, setPendingGamePath] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)
  const [pending, setPending] = useState<{ run: () => void } | null>(null)
  const [closePrompt, setClosePrompt] = useState(false)
  // The setting a launcher failure asked this window to show, and the row that
  // is currently painted for it. The second is cleared after a few seconds so
  // the document does not keep a permanent mark from one launch.
  const [startupFocus, setStartupFocus] = useState<string | null>(null)
  const [highlightField, setHighlightField] = useState<string | null>(null)
  const [navbarOpened, navbarHandlers] = useDisclosure(true)
  const [overlayNavbarOpened, overlayNavbarHandlers] = useDisclosure(false)
  // Label of the operation that covers the window, or null when idle.
  const [busy, setBusy] = useState<string | null>(null)
  const isNarrowWindow = useMediaQuery('(max-width: 47.99375em)')
  const sidebarOpened = isNarrowWindow ? overlayNavbarOpened : navbarOpened
  const toggleSidebar = isNarrowWindow ? overlayNavbarHandlers.toggle : navbarHandlers.toggle
  const dirtyRef = useRef(false)
  // The values the current document arrived with: Go validated them already,
  // so the live pass only has something to ask once the form differs from them.
  const validatedJson = useRef('')

  const form = document?.kind === 'main' ? main : game
  const formJson = useMemo(() => (form ? JSON.stringify(form) : ''), [form])
  const dirty = Boolean(document && formJson !== initial)
  const errors = useMemo(() => issues.filter((issue) => issue.severity === 'error'), [issues])
  const warnings = useMemo(() => issues.filter((issue) => issue.severity === 'warning'), [issues])

  const loadDocument = async (next: Document | null | undefined) => {
    if (!next) return
    // A document has been chosen, so the question about the previous path is
    // over: a dialog left over it would cover the document that just loaded.
    setPendingGamePath(null)
    // Opening a document by hand leaves the focus of the launcher's failure
    // behind; only the startup sequence sets it again after this load.
    setStartupFocus(null)
    setHighlightField(null)
    setDocument(next)
    setError(null)
    if (next.kind === 'main') {
      if (document?.kind !== 'main') setGlobalSection('general')
      const normalized = normalizeMain(next.main)
      setMain(normalized)
      setGame(null)
      setInitial(JSON.stringify(normalized))
      validatedJson.current = JSON.stringify(normalized)
    } else {
      if (document?.kind !== 'game' || document.game !== next.game) setGameSection('commands')
      const normalized = normalizeGame(next.gameForm)
      setGame(normalized)
      setMain(null)
      setInitial(JSON.stringify(normalized))
      validatedJson.current = JSON.stringify(normalized)
    }
    setIssues(next.validationErrors ?? [])
  }

  useEffect(() => {
    let cancelled = false
    void (async () => {
      try {
        const list = await ConfigService.Games()
        if (cancelled) return
        gamesRef.current = list ?? []
        setGames(gamesRef.current)
        try {
          const opened = await ConfigService.OpenStartup()
          if (!cancelled && opened) {
            await loadDocument(opened)
            const focus = await ConfigService.StartupFocus()
            if (!cancelled && focus) setStartupFocus(focus)
          }
        } catch (failure) {
          // No default document is the normal first run: the load screen stays
          // and offers browsing or creating a configuration. A default file
          // that exists but cannot be read is a real error and is shown.
          const message = failureText(failure)
          if (!cancelled && !message.toLowerCase().includes("no launcher configuration")) {
            setError(message)
          }
        }
      } catch (failure) {
        if (!cancelled) setError(failureText(failure))
      } finally {
        if (!cancelled) setLoading(false)
      }
    })()
    return () => {
      cancelled = true
    }
  }, [])

  // A launcher failure names one setting: open its section, then mark the row
  // once the section is painted. The mark is temporary by design, so a document
  // left open does not look like it still has an error.
  useEffect(() => {
    if (!startupFocus || !document) return
    if (document.kind === 'main') setGlobalSection(globalSectionForField(startupFocus))
    else setGameSection(gameSectionForField(startupFocus))
    setHighlightField(null)
    const show = window.setTimeout(() => setHighlightField(startupFocus), 100)
    const clear = window.setTimeout(() => {
      setHighlightField(null)
      setStartupFocus(null)
    }, 8000)
    return () => {
      window.clearTimeout(show)
      window.clearTimeout(clear)
    }
  }, [startupFocus, document])

  // The form is validated in Go, never in TypeScript: the editor and the run
  // have to agree on every rule.
  useEffect(() => {
    if (!document || !form) return
    if (formJson === validatedJson.current) return
    const validating = formJson
    const timer = window.setTimeout(() => {
      void (async () => {
        try {
          const next =
            document.kind === 'main'
              ? await ConfigService.ValidateMain(main as MainForm)
              : await ConfigService.ValidateGame(game as GameForm, document.game, document.mainPath)
          setIssues(next ?? [])
          validatedJson.current = validating
        } catch (failure) {
          setError(failureText(failure))
        }
      })()
    }, 250)
    return () => window.clearTimeout(timer)
  }, [formJson, document?.kind, document?.game])

  useEffect(() => {
    dirtyRef.current = dirty
    void ConfigService.SetDirty(dirty)
  }, [dirty])

  // A close from the window manager is held in Go; this is the window's own
  // Save / Discard / Cancel question. The native prompt alone cannot save.
  useEffect(() => {
    return Events.On('close-requested', () => {
      if (!dirtyRef.current) {
        void SystemService.CloseWindow()
        return
      }
      setClosePrompt(true)
    })
  }, [])

  const guard = (action: () => void) => {
    if (dirty) setPending({ run: action })
    else action()
  }

  const backToLoad = () => {
    setDocument(null)
    setMain(null)
    setGame(null)
    setIssues([])
    setInitial('')
    setError(null)
    setGlobalSection('general')
    setGameSection('commands')
    setGameTemplate(null)
  }

  // The overlay covers the window while Go reads or writes the document, so a
  // slow disk cannot look like a frozen form. The label says what is happening.
  const withBusy = async <T,>(label: string, action: () => Promise<T>): Promise<T> => {
    setBusy(label)
    try {
      return await action()
    } finally {
      setBusy(null)
    }
  }

  const openPath = async (path: string) => {
    if (isGameTemplate(path)) {
      backToLoad()
      setGameTemplate(path)
      return
    }
    let knownGames = gamesRef.current
    if (knownGames.length === 0) {
      try {
        knownGames = (await ConfigService.Games()) ?? []
        gamesRef.current = knownGames
        setGames(knownGames)
      } catch {
        // Opening the document reports the failure with more context.
      }
    }
    if (!isIdentifiedConfigPath(path, knownGames)) {
      setError(null)
      setPendingGamePath(path)
      return
    }
    try {
      await loadDocument(await withBusy('Opening configuration…', () => ConfigService.OpenPath(path)))
    } catch (failure) {
      setError(failureText(failure))
      setDocument(null)
    }
  }

  const openAsGame = async (gameID: string) => {
    if (!pendingGamePath) return
    const path = pendingGamePath
    setPendingGamePath(null)
    try {
      await loadDocument(
        await withBusy('Opening configuration…', () => ConfigService.OpenPathAsGame(path, gameID)),
      )
    } catch (failure) {
      setError(failureText(failure))
      setDocument(null)
    }
  }

  const browseFile = async () => {
    try {
      const path = await ConfigService.SelectFile()
      if (path) await openPath(path)
    } catch (failure) {
      setError(failureText(failure))
    }
  }

  const createMain = async () => {
    try {
      setGlobalSection('general')
      await loadDocument(await withBusy('Creating configuration…', () => ConfigService.CreateMain()))
    } catch (failure) {
      setError(failureText(failure))
    }
  }

  const createGame = async (gameID: string) => {
    try {
      await loadDocument(await withBusy('Creating configuration…', () => ConfigService.CreateGame(gameID)))
    } catch (failure) {
      setError(failureText(failure))
    }
  }

  const openGameTemplate = async (gameID: string) => {
    if (!gameTemplate) return
    try {
      const opened = await withBusy('Opening configuration…', () =>
        ConfigService.OpenGameTemplate(gameTemplate, gameID),
      )
      setGameTemplate(null)
      await loadDocument(opened)
    } catch (failure) {
      setGameTemplate(null)
      setError(failureText(failure))
    }
  }

  const gameTemplateDialog = (
    <Modal
      opened={gameTemplate !== null}
      onClose={() => setGameTemplate(null)}
      title="Choose a game for config.game.toml"
      centered
      size="sm"
      classNames={DIALOG_CLASS_NAMES}
      overlayProps={DIALOG_OVERLAY_PROPS}
    >
      <Stack gap="md">
        <Text size="sm">
          Choose the game this template configures. It will be saved next to the template with
          the name <Code style={{ whiteSpace: "nowrap" }}>config.&lt;game&gt;.toml</Code>
        </Text>
        <Stack gap={6}>
          {games.map((entry) => (
            <Button
              key={entry.id}
              variant="default"
              fullWidth
              justify="flex-start"
              leftSection={<IconDeviceGamepad2 size={16} />}
              onClick={() => void openGameTemplate(entry.id)}
            >
              {entry.name}
            </Button>
          ))}
        </Stack>
      </Stack>
    </Modal>
  )

  const gameSelectionDialog = (
    <Modal
      opened={pendingGamePath !== null}
      onClose={() => setPendingGamePath(null)}
      title="Choose the game for this configuration"
      centered
      size="sm"
      classNames={DIALOG_CLASS_NAMES}
      overlayProps={DIALOG_OVERLAY_PROPS}
    >
      <Stack gap="md">
        <Text size="sm">
          The file name{' '}
          <Code style={{ whiteSpace: "nowrap" }}>
            {pendingGamePath?.split(/[\\/]/).pop() ?? ''}
          </Code>{' '}
          does not identify a game. Choose the game this configuration belongs to; the file will
          keep its current name and path.
        </Text>
        <Stack gap={4}>
          {games.map((entry) => (
            <Button
              key={entry.id}
              size="sm"
              variant="default"
              fullWidth
              justify="flex-start"
              leftSection={<IconDeviceGamepad2 size={16} />}
              onClick={() => void openAsGame(entry.id)}
            >
              {entry.name}
            </Button>
          ))}
        </Stack>
      </Stack>
    </Modal>
  )

  const save = async (saveAs: boolean): Promise<boolean> => {
    if (!document || !form || saving) return false
    setSaving(true)
    setBusy('Saving configuration…')
    setError(null)
    try {
      let path = document.path
      if (saveAs) {
        const chosen = await ConfigService.SelectSaveDestination(document.suggestedName)
        if (!chosen) return false
        path = chosen
      }
      let saved: Document | null
      if (document.kind === 'main') {
        saved = await ConfigService.SaveMain(path, main as MainForm, JSON.parse(initial) as MainForm, true)
      } else {
        saved = await ConfigService.SaveGame(
          path,
          document.game,
          game as GameForm,
          JSON.parse(initial) as GameForm,
          true,
        )
      }
      if (!saved) return false
      await loadDocument(saved)
      notifications.show({ message: 'Configuration saved.', color: 'teal' })
      return true
    } catch (failure) {
      setError(failureText(failure))
      return false
    } finally {
      setSaving(false)
      setBusy(null)
    }
  }

  const saveAndContinue = async (continueAfterSave: () => void) => {
    if (await save(false)) continueAfterSave()
  }

  useEffect(() => {
    return Events.On('files-dropped', (event) => {
      const files = (event.data as { files?: string[] }).files ?? []
      const path = files[0]
      if (!path) return
      guard(() => void openPath(path))
    })
  }, [dirty, document])

  if (loading) {
    return (
      <Center mih="100vh">
        <Loader size="sm" />
      </Center>
    )
  }

  if (!document || !form) {
    return (
      <>
        <ScrollArea h="100vh" type="auto">
          <Center mih="100vh" p="md">
            <Stack w="100%" maw={520} gap="sm">
              <Stack gap={6} align="center">
                <IconFileText size={48} stroke={1.4} className="hero-icon" />
                <Title order={2} ta="center">
                  Load launcher configuration
                </Title>
                <Text size="sm" c="dimmed" ta="center">
                  Select a launcher or per-game configuration file to see and edit
                </Text>
              </Stack>

              <Paper
                id="config-dropzone"
                data-file-drop-target
                withBorder
                radius="md"
                p="lg"
                className="dropzone"
                onClick={() => void browseFile()}
              >
                <Stack align="center" gap="sm">
                  <IconFileUpload size={34} stroke={1.4} className="dropzone-icon" />
                  <Text fw={600}>Drag your configuration file here</Text>
                  <Text size="sm" c="dimmed">
                    or browse your files to select it
                  </Text>
                  <Button
                    variant="default"
                    leftSection={<IconFolderOpen size={16} />}
                    mt="xs"
                    onClick={(event) => {
                      event.stopPropagation()
                      void browseFile()
                    }}
                  >
                    Browse file
                  </Button>
                </Stack>
              </Paper>

              <Button size="md" leftSection={<IconFilePlus size={16} />} onClick={() => guard(() => void createMain())}>
                Create new configuration
              </Button>
              <Menu position="bottom" width={240}>
                <Menu.Target>
                  <Button
                    size="md"
                    variant="default"
                    leftSection={<IconDeviceGamepad2 size={16} />}
                    rightSection={<IconChevronDown size={16} />}
                    disabled={games.length === 0}
                  >
                    Create a game configuration file
                  </Button>
                </Menu.Target>
                <Menu.Dropdown>
                  {games.map((entry) => (
                    <Menu.Item key={entry.id} onClick={() => void createGame(entry.id)}>
                      {entry.name}
                    </Menu.Item>
                  ))}
                </Menu.Dropdown>
              </Menu>

              {error && <InfoBar severity="error">{error}</InfoBar>}
            </Stack>
          </Center>
        </ScrollArea>
        {gameTemplateDialog}
        {gameSelectionDialog}
      </>
    )
  }

  const activeSection = GLOBAL_SECTION_INFO[globalSection]
  const hasCertificateStore = games.find((entry) => entry.id === document.game)?.hasCertificateStore ?? true
  const activeGameSectionKey: GameSection =
    !hasCertificateStore && gameSection === 'certificates' ? 'commands' : gameSection
  const activeGameSection = GAME_SECTION_INFO[activeGameSectionKey]
  const gameNavItems = GAME_NAV_ITEMS.filter((item) => hasCertificateStore || item.key !== 'certificates')
  // The header names the page being edited, like every other page: the game
  // document's sections are its navigation, and the game is identified by the
  // window title and the file at the foot of the rail.
  const title = document.kind === 'main' ? activeSection.title : activeGameSection.title
  const subtitle =
    document.kind === 'main'
      ? activeSection.subtitle
      : hasCertificateStore
        ? activeGameSection.subtitle
        : (activeGameSection.noStoreSubtitle ?? activeGameSection.subtitle)
  const fileName = document.path.split(/[\\/]/).pop() || document.suggestedName

  return (
    <>
      <AppShell
        header={{ height: 64 }}
        navbar={{
          width: 240,
          breakpoint: 'sm',
          collapsed: { mobile: !overlayNavbarOpened, desktop: !navbarOpened },
        }}
        padding="lg"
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
                <Group gap="xs" wrap="nowrap">
                  <Text className="app-page-title">{title}</Text>
                  {dirty && (
                    <Badge size="xs" color="yellow" variant="light">
                      Unsaved
                    </Badge>
                  )}
                </Group>
                <Text size="xs" c="dimmed" truncate>
                  {subtitle}
                </Text>
              </Box>
            </Group>
            <Group gap="md" wrap="nowrap" style={{ flexShrink: 0 }}>
              <Button.Group>
                <Button
                  leftSection={<IconDeviceFloppy size={16} />}
                  onClick={() => void save(false)}
                  disabled={errors.length > 0 || saving}
                >
                  Save
                </Button>
                {/* The same advanced options as the server configurator: a new
                    document already knows where it goes, so only an existing
                    one offers the save-as dropdown. */}
                {!document.new && (
                  <Menu position="bottom-end" width={190}>
                    <Menu.Target>
                      <Button px={8} aria-label="More save options" disabled={errors.length > 0 || saving}>
                        <IconChevronDown size={16} />
                      </Button>
                    </Menu.Target>
                    <Menu.Dropdown>
                      <Menu.Item
                        leftSection={<IconDeviceFloppy size={16} />}
                        onClick={() => void save(true)}
                        disabled={errors.length > 0 || saving}
                      >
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
                  width: 240,
                  background: 'color-mix(in srgb, var(--mantine-color-default) 90%, transparent)',
                  backdropFilter: 'blur(28px) saturate(150%)',
                  boxShadow: 'var(--mantine-shadow-md)',
                }
              : undefined
          }
        >
          <style>{WINUI_NAV_ITEM_CSS}</style>
          <AppShell.Section px={20} pt="sm" pb={2}>
            <AppBrand product="Launcher Configurator" />
          </AppShell.Section>
          <AppShell.Section grow component={ScrollArea} px={12} py="sm">
            {document.kind === 'main' ? (
              GLOBAL_NAV_ITEMS.map((item) => (
                <NavLink
                  key={item.key}
                  label={item.label}
                  leftSection={item.icon}
                  active={globalSection === item.key}
                  onClick={() => {
                    setGlobalSection(item.key)
                    if (isNarrowWindow) overlayNavbarHandlers.close()
                  }}
                  className={WINUI_NAV_ITEM_CLASS}
                  styles={WINUI_NAV_ITEM_STYLES}
                />
              ))
            ) : (
              gameNavItems.map((item) => (
                <NavLink
                  key={item.key}
                  label={item.label}
                  leftSection={item.icon}
                  active={activeGameSectionKey === item.key}
                  onClick={() => {
                    setGameSection(item.key)
                    if (isNarrowWindow) overlayNavbarHandlers.close()
                  }}
                  className={WINUI_NAV_ITEM_CLASS}
                  styles={WINUI_NAV_ITEM_STYLES}
                />
              ))
            )}
          </AppShell.Section>
          <AppShell.Section px={12} py="xs">
            <Group gap={8} wrap="nowrap">
              <Box w={8} h={8} bg={dirty ? 'yellow' : 'teal'} style={{ borderRadius: 999, flexShrink: 0 }} />
              <Text
                size="xs"
                c="dimmed"
                truncate
                style={{ flex: 1 }}
                title={document.path || document.suggestedName}
              >
                {document.new ? 'New configuration' : fileName}
              </Text>
              <Tooltip label="Open another configuration file" withArrow openDelay={400}>
                <ActionIcon
                  variant="subtle"
                  size="sm"
                  onClick={() => guard(backToLoad)}
                  aria-label="Open another configuration file"
                >
                  <IconFolderOpen size={15} stroke={1.6} />
                </ActionIcon>
              </Tooltip>
            </Group>
          </AppShell.Section>
        </AppShell.Navbar>

        <AppShell.Main
          style={{
            paddingTop: 'var(--app-shell-padding, 1.5rem)',
            height: 'calc(100dvh - var(--app-shell-header-offset, 4rem))',
            minHeight: 0,
            overflowX: 'hidden',
            overflowY: 'auto',
          }}
        >
          <Stack gap="md" maw={1080}>
            {error && <InfoBar severity="error">{error}</InfoBar>}
            {errors.length > 0 && (
              <IssueSummary tone="error" issues={errors} labelFor={issueLabel} onSelect={setStartupFocus} />
            )}
            {warnings.length > 0 && (
              <IssueSummary
                tone="warning"
                issues={warnings}
                labelFor={issueLabel}
                onSelect={setStartupFocus}
              />
            )}
            <HighlightedFieldContext.Provider value={highlightField}>
            {document.kind === 'main' ? (
              <GlobalPage
                section={globalSection}
                form={main as MainForm}
                games={games}
                issues={issues}
                sources={document.sources ?? {}}
                onChange={setMain}
                onBrowseServer={() => ConfigService.SelectExecutable()}
                onBrowseManager={() => ConfigService.SelectExecutable()}
              />
            ) : (
              <GamePage
                section={activeGameSectionKey}
                form={game as GameForm}
                gameID={document.game}
                hasCertificateStore={hasCertificateStore}
                issues={issues}
                sources={document.sources ?? {}}
                onChange={setGame}
                onBrowseClient={() => ConfigService.SelectExecutable()}
                onBrowseClientPath={() => ConfigService.SelectFolder()}
                onBrowseIsolationPath={() => ConfigService.SelectFolder()}
              />
            )}
            </HighlightedFieldContext.Provider>
          </Stack>
        </AppShell.Main>
      </AppShell>

      {gameTemplateDialog}
      {gameSelectionDialog}
      <LoadingOverlay opened={busy !== null} label={busy ?? undefined} />

      <Modal
        opened={pending !== null}
        onClose={() => setPending(null)}
        title="Discard unsaved changes?"
        centered
        size="sm"
        classNames={DIALOG_CLASS_NAMES}
        overlayProps={DIALOG_OVERLAY_PROPS}
      >
        <Stack gap="md">
          <Text size="sm">The current document has changes that have not been saved.</Text>
          <Group justify="flex-end">
            <Button variant="light" onClick={() => setPending(null)}>
              Cancel
            </Button>
            <Button
              color="red"
              onClick={() => {
                const run = pending?.run
                setPending(null)
                run?.()
              }}
            >
              Discard
            </Button>
            <Button
              disabled={errors.length > 0 || saving}
              onClick={() => {
                const run = pending?.run
                void saveAndContinue(() => {
                  setPending(null)
                  run?.()
                })
              }}
            >
              Save
            </Button>
          </Group>
        </Stack>
      </Modal>

      <Modal
        opened={closePrompt}
        onClose={() => setClosePrompt(false)}
        title="Save changes before closing?"
        centered
        size="sm"
        classNames={DIALOG_CLASS_NAMES}
        overlayProps={DIALOG_OVERLAY_PROPS}
      >
        <Stack gap="md">
          <Text size="sm">The current document has changes that have not been saved.</Text>
          <Group justify="flex-end">
            <Button variant="light" onClick={() => setClosePrompt(false)}>
              Cancel
            </Button>
            <Button
              color="red"
              onClick={() => {
                setClosePrompt(false)
                void SystemService.CloseWindow()
              }}
            >
              Discard
            </Button>
            <Button
              disabled={errors.length > 0 || saving}
              onClick={() => {
                void saveAndContinue(() => {
                  setClosePrompt(false)
                  void SystemService.CloseWindow()
                })
              }}
            >
              Save
            </Button>
          </Group>
        </Stack>
      </Modal>
    </>
  )
}
