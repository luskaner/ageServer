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
  IconRefresh,
  IconServer,
  IconSettings,
  IconTerminal2,
} from '@tabler/icons-react'
import { Events } from '@wailsio/runtime'
import { InfoBar } from '@ageserver/ui'
import { ConfigService, SystemService } from '../bindings/github.com/luskaner/ageServer/gui/launcher/config'
import { HighlightedFieldContext } from './components/Fields'
import { GlobalPage, type GlobalSection } from './pages/GlobalPage'
import { GamePage, type GameSection } from './pages/GamePage'
import type { Document, GameForm, Info, MainForm, ValidationError } from './types'
import { gameName, normalizeGame, normalizeMain } from './types'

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

const GAME_SECTION_INFO: Record<GameSection, { subtitle: string; noStoreSubtitle?: string }> = {
  commands: {
    subtitle: 'Commands that run around the launch.',
  },
  client: {
    subtitle: 'The game launcher and where the game is installed.',
    noStoreSubtitle: 'The game launcher.',
  },
  certificates: {
    subtitle: 'The server certificate this game trusts from its own store.',
  },
  isolation: {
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

// Same WinUI navigation item as the server configurator: a neutral rounded
// hover/selected fill and a short accent bar, not Mantine's accent-tinted row.
const NAV_ITEM_CLASS = 'winui-nav-item'
const NAV_ITEM_STYLES = { root: { borderRadius: 4, paddingBlock: 8, paddingInline: 8 } }
const NAV_ITEM_CSS = `
  .${NAV_ITEM_CLASS} [data-position='left'] { color: var(--mantine-color-dimmed); }
  @media (hover: hover) {
    .${NAV_ITEM_CLASS}:hover { background-color: color-mix(in srgb, var(--mantine-color-text) 5%, transparent); }
  }
  .${NAV_ITEM_CLASS}[data-active] {
    background-color: color-mix(in srgb, var(--mantine-color-text) 7%, transparent);
    color: var(--mantine-color-text);
  }
  .${NAV_ITEM_CLASS}[data-active] [data-position='left'] { color: var(--mantine-color-text); }
`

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
  return games.some((entry) => base === `config.${entry.id}.toml`)
}

/** The section that holds a global setting named by a launcher failure. */
function globalSectionForField(field: string): GlobalSection {
  if (field === 'Server.Executable' || field === 'Server.ExecutableArgs') return 'programs'
  if (field === 'Server.AnnouncePorts' || field === 'Server.AnnounceMulticastGroups') return 'programs'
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
  const isNarrowWindow = useMediaQuery('(max-width: 47.99375em)')
  const sidebarOpened = isNarrowWindow ? overlayNavbarOpened : navbarOpened
  const toggleSidebar = isNarrowWindow ? overlayNavbarHandlers.toggle : navbarHandlers.toggle
  const dirtyRef = useRef(false)

  const form = document?.kind === 'main' ? main : game
  const formJson = form ? JSON.stringify(form) : ''
  const dirty = Boolean(document && formJson !== initial)
  const errors = useMemo(() => issues.filter((issue) => issue.severity === 'error'), [issues])
  const warnings = useMemo(() => issues.filter((issue) => issue.severity === 'warning'), [issues])

  const loadDocument = async (next: Document | null | undefined) => {
    if (!next) return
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
    } else {
      if (document?.kind !== 'game' || document.game !== next.game) setGameSection('commands')
      const normalized = normalizeGame(next.gameForm)
      setGame(normalized)
      setMain(null)
      setInitial(JSON.stringify(normalized))
    }
    setIssues(next.validationErrors ?? [])
  }

  useEffect(() => {
    let cancelled = false
    void (async () => {
      try {
        const list = await ConfigService.Games()
        if (cancelled) return
        setGames(list ?? [])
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
    const timer = window.setTimeout(() => {
      void (async () => {
        try {
          const next =
            document.kind === 'main'
              ? await ConfigService.ValidateMain(main as MainForm)
              : await ConfigService.ValidateGame(game as GameForm, document.game, document.mainPath)
          setIssues(next ?? [])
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

  const openPath = async (path: string) => {
    if (isGameTemplate(path)) {
      backToLoad()
      setGameTemplate(path)
      return
    }
    if (!isIdentifiedConfigPath(path, games)) {
      setError(null)
      setPendingGamePath(path)
      return
    }
    try {
      await loadDocument(await ConfigService.OpenPath(path))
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
      await loadDocument(await ConfigService.OpenPathAsGame(path, gameID))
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
      await loadDocument(await ConfigService.CreateMain())
    } catch (failure) {
      setError(failureText(failure))
    }
  }

  const createGame = async (gameID: string) => {
    try {
      await loadDocument(await ConfigService.CreateGame(gameID))
    } catch (failure) {
      setError(failureText(failure))
    }
  }

  const openGameTemplate = async (gameID: string) => {
    if (!gameTemplate) return
    try {
      const opened = await ConfigService.OpenGameTemplate(gameTemplate, gameID)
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

  const reload = () => {
    if (!document) return
    guard(() => {
      void (async () => {
        try {
          if (document.kind === 'main' && document.new) {
            await loadDocument(await ConfigService.CreateMain())
          } else if (document.kind === 'game' && document.new) {
            await loadDocument(await ConfigService.CreateGame(document.game))
          } else if (document.kind === 'game') {
            await loadDocument(await ConfigService.OpenPathAsGame(document.path, document.game))
          } else {
            await loadDocument(await ConfigService.OpenPath(document.path))
          }
        } catch (failure) {
          setError(failureText(failure))
        }
      })()
    })
  }

  const save = async (saveAs: boolean): Promise<boolean> => {
    if (!document || !form || saving) return false
    setSaving(true)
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
    }
  }

  const saveAndContinue = async (continueAfterSave: () => void) => {
    if (await save(false)) continueAfterSave()
  }

  const reveal = async () => {
    if (!document) return
    try {
      await SystemService.Reveal(document.path)
    } catch (failure) {
      setError(failureText(failure))
    }
  }

  const pickExecutable = async (apply: (path: string) => void) => {
    try {
      const path = await ConfigService.SelectExecutable()
      if (path) apply(path)
    } catch (failure) {
      setError(failureText(failure))
    }
  }

  const pickFolder = async (apply: (path: string) => void) => {
    try {
      const path = await ConfigService.SelectFolder()
      if (path) apply(path)
    } catch (failure) {
      setError(failureText(failure))
    }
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
  const title = document.kind === 'main' ? activeSection.title : gameName(games, document.game)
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
                  <Title order={3}>{title}</Title>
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
                <Menu position="bottom-end" width={210}>
                  <Menu.Target>
                    <Button px={8} aria-label="More save options">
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
                    <Menu.Item leftSection={<IconRefresh size={16} />} onClick={reload}>
                      Reload
                    </Menu.Item>
                    <Menu.Item leftSection={<IconFolderOpen size={16} />} onClick={() => void reveal()}>
                      Open folder
                    </Menu.Item>
                    <Menu.Divider />
                    <Menu.Item
                      leftSection={<IconFilePlus size={16} />}
                      onClick={() => guard(() => void createMain())}
                    >
                      New global configuration
                    </Menu.Item>
                  </Menu.Dropdown>
                </Menu>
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
          <style>{NAV_ITEM_CSS}</style>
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
                  className={NAV_ITEM_CLASS}
                  styles={NAV_ITEM_STYLES}
                />
              ))
            ) : (
              <>
                <Group gap={8} px={8} py={6} wrap="nowrap">
                  <IconDeviceGamepad2 size={18} stroke={1.6} />
                  <Text size="sm" fw={600} truncate>
                    {gameName(games, document.game)}
                  </Text>
                </Group>
                {gameNavItems.map((item) => (
                  <NavLink
                    key={item.key}
                    label={item.label}
                    leftSection={item.icon}
                    active={activeGameSectionKey === item.key}
                    onClick={() => {
                      setGameSection(item.key)
                      if (isNarrowWindow) overlayNavbarHandlers.close()
                    }}
                    className={NAV_ITEM_CLASS}
                    styles={NAV_ITEM_STYLES}
                  />
                ))}
              </>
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
              <InfoBar severity="error">
                {errors.length} error{errors.length === 1 ? '' : 's'} block saving:{' '}
                {[...new Set(errors.map((issue) => issue.field))].join(', ')}.
              </InfoBar>
            )}
            {warnings.length > 0 && (
              <InfoBar severity="warning">
                {warnings.length} warning{warnings.length === 1 ? '' : 's'}; they do not block saving.
              </InfoBar>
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
                onBrowseServer={() =>
                  void pickExecutable((path) =>
                    setMain((current) => (current ? { ...current, server: { ...current.server, executable: path } } : current)),
                  )
                }
                onBrowseManager={() =>
                  void pickExecutable((path) =>
                    setMain((current) =>
                      current
                        ? {
                            ...current,
                            battleServerManager: { ...current.battleServerManager, executable: path },
                          }
                        : current,
                    ),
                  )
                }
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
                onBrowseClient={() =>
                  void pickExecutable((path) =>
                    setGame((current) => (current ? { ...current, client: { ...current.client, executable: path } } : current)),
                  )
                }
                onBrowseClientPath={() =>
                  void pickFolder((path) =>
                    setGame((current) => (current ? { ...current, client: { ...current.client, path } } : current)),
                  )
                }
                onBrowseIsolationPath={() =>
                  void pickFolder((path) =>
                    setGame((current) => (current ? { ...current, isolation: { ...current.isolation, path } } : current)),
                  )
                }
              />
            )}
            </HighlightedFieldContext.Provider>
          </Stack>
        </AppShell.Main>
      </AppShell>

      {gameTemplateDialog}
      {gameSelectionDialog}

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
