import { useEffect, useMemo, useRef, useState } from 'react'
import {
  Badge,
  Button,
  Card,
  Center,
  Code,
  Group,
  Loader,
  Modal,
  Stack,
  Text,
  Title,
  UnstyledButton,
} from '@mantine/core'
import { notifications } from '@mantine/notifications'
import {
  IconDeviceFloppy,
  IconFilePlus,
  IconFolder,
  IconFolderOpen,
  IconRefresh,
  IconWorld,
} from '@tabler/icons-react'
import { Events } from '@wailsio/runtime'
import { InfoBar } from '@ageserver/ui'
import { ConfigService, SystemService } from '../bindings/github.com/luskaner/ageServer/gui/launcher/config'
import { GlobalPage } from './pages/GlobalPage'
import { GamePage } from './pages/GamePage'
import type { Document, GameForm, Info, MainForm, ValidationError } from './types'
import { gameName, normalizeGame, normalizeMain } from './types'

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

export default function App() {
  const [games, setGames] = useState<Info[]>([])
  const [defaultPaths, setDefaultPaths] = useState<string[]>([])
  const [configured, setConfigured] = useState<string[]>([])
  const [document, setDocument] = useState<Document | null>(null)
  const [main, setMain] = useState<MainForm | null>(null)
  const [game, setGame] = useState<GameForm | null>(null)
  const [initial, setInitial] = useState('')
  const [issues, setIssues] = useState<ValidationError[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)
  const [pending, setPending] = useState<{ run: () => void } | null>(null)
  const [closePrompt, setClosePrompt] = useState(false)
  const dirtyRef = useRef(false)
  // The load screen tells the difference between "the default file is not
  // there" (normal, offer the paths) and a file that could not be read.
  const [loadHint, setLoadHint] = useState('')

  const form = document?.kind === 'main' ? main : game
  const formJson = form ? JSON.stringify(form) : ''
  const dirty = Boolean(document && formJson !== initial)
  const errors = useMemo(() => issues.filter((issue) => issue.severity === 'error'), [issues])
  const warnings = useMemo(() => issues.filter((issue) => issue.severity === 'warning'), [issues])

  const refreshConfigured = async (mainPath: string) => {
    try {
      setConfigured((await ConfigService.ConfiguredGames(mainPath)) ?? [])
    } catch {
      setConfigured([])
    }
  }

  const loadDocument = async (next: Document | null | undefined) => {
    if (!next) return
    setDocument(next)
    setError(null)
    setLoadHint('')
    if (next.kind === 'main') {
      const normalized = normalizeMain(next.main)
      setMain(normalized)
      setGame(null)
      setInitial(JSON.stringify(normalized))
    } else {
      const normalized = normalizeGame(next.gameForm)
      setGame(normalized)
      setMain(null)
      setInitial(JSON.stringify(normalized))
    }
    setIssues(next.validationErrors ?? [])
    await refreshConfigured(next.mainPath || next.path)
  }

  useEffect(() => {
    let cancelled = false
    void (async () => {
      try {
        const [list, paths] = await Promise.all([
          ConfigService.Games(),
          ConfigService.DefaultPaths(),
        ])
        if (cancelled) return
        setGames(list ?? [])
        setDefaultPaths(paths ?? [])
        try {
          const opened = await ConfigService.OpenDefault()
          if (!cancelled && opened) await loadDocument(opened)
        } catch (failure) {
          // No default document is the normal first run: the load screen
          // stays and names the paths that were tried.
          if (!cancelled) setLoadHint(failureText(failure))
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

  const openPath = async (path: string) => {
    try {
      await loadDocument(await ConfigService.OpenPath(path))
    } catch (failure) {
      setError(failureText(failure))
      setDocument(null)
    }
  }

  const openDefault = async () => {
    try {
      await loadDocument(await ConfigService.OpenDefault())
    } catch (failure) {
      setError(failureText(failure))
    }
  }

  const browseFile = async () => {
    try {
      const opened = await ConfigService.SelectFile()
      if (opened) await loadDocument(opened)
    } catch (failure) {
      setError(failureText(failure))
    }
  }

  const createMain = async () => {
    try {
      await loadDocument(await ConfigService.CreateMain())
    } catch (failure) {
      setError(failureText(failure))
    }
  }

  const openGame = (gameID: string) => {
    if (!document) return
    guard(() => {
      void (async () => {
        try {
          await loadDocument(await ConfigService.OpenGame(document.mainPath, gameID))
        } catch (failure) {
          setError(failureText(failure))
        }
      })()
    })
  }

  const openGlobal = () => {
    if (!document) return
    guard(() => {
      if (document.kind === 'main') return
      void openPath(document.mainPath)
    })
  }

  const reload = () => {
    if (!document) return
    guard(() => {
      void (async () => {
        try {
          if (document.kind === 'main' && document.new) {
            await loadDocument(await ConfigService.CreateMain())
          } else if (document.kind === 'game' && document.new) {
            await loadDocument(await ConfigService.CreateGame(document.game))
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
      <Center mih="100vh" p="xl">
        <Card withBorder radius="md" p="xl" maw={680} w="100%" className="config-card">
          <Stack gap="md">
            <div>
              <Title order={3}>ageServer Launcher Configurator</Title>
              <Text size="sm" c="dimmed" mt={4}>
                Edit the launcher's global configuration or one game at a time. A game
                configuration is opened from the game list once a global file is open.
              </Text>
            </div>
            {error && <InfoBar severity="error">{error}</InfoBar>}
            {loadHint && <InfoBar severity="info">{loadHint}</InfoBar>}
            <Group>
              <Button leftSection={<IconFolderOpen size={16} />} onClick={() => void openDefault()}>
                Open default configuration
              </Button>
              <Button variant="light" leftSection={<IconFolder size={16} />} onClick={() => void browseFile()}>
                Browse
              </Button>
              <Button
                variant="light"
                leftSection={<IconFilePlus size={16} />}
                onClick={() => guard(() => void createMain())}
              >
                Create new configuration
              </Button>
            </Group>
            <div>
              <Text size="xs" fw={600} mb={4}>
                Paths tried by the default action
              </Text>
              <Code block>{defaultPaths.join('\n')}</Code>
            </div>
            <Text size="xs" c="dimmed">
              Drag a config.toml or config.&lt;game&gt;.toml file anywhere onto this window to open it.
            </Text>
          </Stack>
        </Card>
      </Center>
    )
  }

  const title =
    document.kind === 'main'
      ? 'Launcher configuration'
      : `${gameName(games, document.game)} configuration`

  return (
    <>
      <div className="config-shell">
        <aside className="config-rail">
          <div className="config-brand">
            <IconWorld size={20} stroke={1.8} />
            <div>
              <Text size="sm" fw={700} lh={1.1}>
                ageServer
              </Text>
              <Text size="xs" c="dimmed" lh={1.2}>
                Launcher config
              </Text>
            </div>
          </div>
          <nav className="config-nav">
            <Text size="xs" fw={600} c="dimmed" tt="uppercase" px="sm" mt="md">
              Global
            </Text>
            <UnstyledButton
              className={`config-nav-item${document.kind === 'main' ? ' is-active' : ''}`}
              onClick={() => openGlobal()}
            >
              <span>config.toml</span>
              {document.kind === 'main' && dirty && <span className="config-dirty" title="Unsaved changes" />}
            </UnstyledButton>
            <Text size="xs" fw={600} c="dimmed" tt="uppercase" px="sm" mt="md">
              Games
            </Text>
            {games.map((entry) => (
              <UnstyledButton
                key={entry.id}
                className={`config-nav-item${document.kind === 'game' && document.game === entry.id ? ' is-active' : ''}`}
                onClick={() => openGame(entry.id)}
              >
                <span>
                  <Text size="sm" fw={500} lh={1.2}>
                    {entry.code}
                  </Text>
                  <Text size="xs" c="dimmed" lh={1.2}>
                    config.{entry.id}.toml
                  </Text>
                </span>
                <Badge
                  size="xs"
                  variant="light"
                  color={configured.includes(entry.id) ? 'teal' : 'gray'}
                  title={configured.includes(entry.id) ? 'Configured' : 'Defaults'}
                >
                  {configured.includes(entry.id) ? 'Configured' : 'Defaults'}
                </Badge>
              </UnstyledButton>
            ))}
            {games.length === 0 && (
              <Text size="xs" c="dimmed" px="sm">
                No games reported.
              </Text>
            )}
          </nav>
          <Stack gap="xs" className="config-rail-footer">
            <Button
              variant="subtle"
              size="compact-sm"
              leftSection={<IconFolder size={14} />}
              onClick={() => guard(() => void browseFile())}
            >
              Open another file
            </Button>
            <Button
              variant="subtle"
              size="compact-sm"
              leftSection={<IconFilePlus size={14} />}
              onClick={() => guard(() => void createMain())}
            >
              New global configuration
            </Button>
          </Stack>
        </aside>

        <div className="config-main">
          <header className="config-header">
            <div className="config-title">
              <Group gap="xs" wrap="nowrap">
                <Title order={4} lh={1.2}>
                  {title}
                </Title>
                {dirty && <Badge size="xs" color="yellow" variant="light">Unsaved</Badge>}
                {document.new && <Badge size="xs" variant="light">New</Badge>}
              </Group>
              <Text size="xs" c="dimmed" className="config-path">
                {document.path}
              </Text>
            </div>
            <Group gap="xs" wrap="nowrap">
              <Button
                size="compact-sm"
                leftSection={<IconDeviceFloppy size={15} />}
                onClick={() => void save(false)}
                disabled={errors.length > 0 || saving}
              >
                Save
              </Button>
              <Button
                size="compact-sm"
                variant="light"
                onClick={() => void save(true)}
                disabled={errors.length > 0 || saving}
              >
                Save as
              </Button>
              <Button
                size="compact-sm"
                variant="subtle"
                leftSection={<IconRefresh size={15} />}
                onClick={reload}
              >
                Reload
              </Button>
              <Button
                size="compact-sm"
                variant="subtle"
                leftSection={<IconFolderOpen size={15} />}
                onClick={() => void reveal()}
              >
                Open folder
              </Button>
            </Group>
          </header>

          <div className="config-body">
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
            {document.kind === 'main' ? (
              <GlobalPage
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
                form={game as GameForm}
                gameID={document.game}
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
          </div>
        </div>
      </div>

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
