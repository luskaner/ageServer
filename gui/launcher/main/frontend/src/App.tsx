import { useEffect, useRef, useState } from 'react'
import { Button, Center, Code, Group, Loader, Modal, Stack, Text, Title } from '@mantine/core'
import { IconArrowLeft, IconPlayerPlay, IconPlayerStop, IconX } from '@tabler/icons-react'
import { Events } from '@wailsio/runtime'
import { InfoBar, LogEntry } from '@ageserver/ui'
import {
  Answer,
  AnswerResult,
  ConfigurationTarget,
  GameView,
  MissingKind,
  RunOptions,
  RunService,
  RevertKind,
  RevertOutcome,
  SessionPlan,
  StartOutcome,
  SystemService,
  UIState,
} from '../bindings/github.com/luskaner/ageServer/gui/launcher'
import { GamePicker } from './components/GamePicker'
import { ConfigurationMenu } from './components/ConfigurationMenu'
import { LauncherShell } from './components/LauncherShell'
import { CountdownButton } from './components/CountdownButton'
import { SessionPanel } from './components/SessionPanel'
import { LaunchPage, LaunchStep, PromptRequest, RecoverAction } from './components/LaunchPage'
import { useCountdown } from './useCountdown'
import { presentationOf } from './games'

type Screen = 'boot' | 'info' | 'games' | 'session' | 'launch'

/**
 * Seconds the session step waits before launching by itself, and the seconds a
 * successful result stays on screen before the window closes. Both are counts a
 * person can read: the bar empties over exactly this long.
 */
const AUTO_LAUNCH_SECONDS = 10
const AUTO_CLOSE_SECONDS = 10

/**
 * The window is transparent so the native backdrop shows through, which would
 * also make a dialog see-through: the kit's classes give it the opaque panel of
 * every other prompt, and the overlay is stated with its own colour and blur so
 * it dims the page behind the dialog instead of leaving it floating on it.
 */
const DIALOG_CLASS_NAMES = {
  content: 'app-modal-content',
  header: 'app-modal-header',
  title: 'app-modal-title',
}
const DIALOG_OVERLAY_PROPS = { backgroundOpacity: 0.6, blur: 2 }

/**
 * The lines the terminal keeps. The run's file log has all of them; the window
 * holds the tail, which is what a person reads and what the copy action copies.
 */
const MAX_LOG_LINES = 2000

function emptyOptions(): RunOptions {
  return {
    serverStart: '',
    serverStop: '',
    serverHost: '',
    clientExe: '',
    clientPath: '',
    isolationPath: '',
  }
}

/**
 * failureState turns a rejected bound call into the info screen's state. Without
 * Startup and Games there is nothing to paint, and a spinner that never ends
 * would look like a hang instead of the failure it is.
 */
function failureState(failure: unknown): UIState {
  return { kind: 'error', message: String(failure), usage: '', game: '', version: '' }
}

/** The last step the run announced; the launch step shows only this line. */
function lastStep(entries: LogEntry[]): string | undefined {
  for (let index = entries.length - 1; index >= 0; index -= 1) {
    if (entries[index].level === 'step') return entries[index].text
  }
  return undefined
}

export default function App() {
  const [screen, setScreen] = useState<Screen>('boot')
  const [info, setInfo] = useState<UIState | null>(null)
  const [version, setVersion] = useState('')
  const [games, setGames] = useState<GameView[]>([])
  const [game, setGame] = useState<GameView | null>(null)
  const [plan, setPlan] = useState<SessionPlan | null>(null)
  const [log, setLog] = useState<LogEntry[]>([])
  const [steps, setSteps] = useState<LaunchStep[]>([])
  const [launchStep, setLaunchStep] = useState<string | null>(null)
  const [spinner, setSpinner] = useState<string | undefined>(undefined)
  const [notice, setNotice] = useState<string | null>(null)
  // A server the window chose could not be used: the question stays on screen
  // and this is the dialog that says why, so another answer can be given
  // without leaving the page.
  const [alert, setAlert] = useState<string | null>(null)
  // What a recovery decided, in the words of the failure that offered it: a value
  // this run uses that the configuration does not have. It belongs to the run it
  // started, so the next launch clears it.
  const [memory, setMemory] = useState<string | null>(null)
  const [prompt, setPrompt] = useState<PromptRequest | null>(null)
  // The host or address an accepted answer is connecting to. The question is
  // closed by the answer and the run needs a moment to reach the server, so the
  // dialog says the connection while the page below stays as it is.
  const [connecting, setConnecting] = useState<string | null>(null)
  const [outcome, setOutcome] = useState<StartOutcome | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [revert, setRevert] = useState<RevertOutcome | null>(null)
  // A game whose configuration cannot even be resolved keeps the picker, and
  // this is where its editor has to open when the failure is a setting.
  const [resolveTarget, setResolveTarget] = useState<ConfigurationTarget | null>(null)
  // A failure can point the editor at the setting that has to be corrected. The
  // editor is a separate window; if it cannot be started, the reason is read
  // here instead of disappearing with the click.
  const [configurationError, setConfigurationError] = useState<string | null>(null)
  // Whether the session may launch on its own. It is armed when the session comes
  // from the game picker and disarmed by the first interaction there: a window
  // nobody touched starts the game, and a window somebody is reading does not.
  const [autoLaunch, setAutoLaunch] = useState(false)
  // Whether the window may close on its own after a successful launch. It is
  // armed by the run that succeeds and disarmed by Stay: a window nobody is
  // reading closes itself, and a window somebody stopped to read stays.
  const [autoClose, setAutoClose] = useState(true)
  const [reverting, setReverting] = useState(false)
  // A failure is news the person has to acknowledge. It is raised as a dialog
  // once per run and never moves the page: the step that stopped the launch is
  // what stays under it, which for the server verification is the server page.
  const [failureSeen, setFailureSeen] = useState(false)
  // The step the rail asked to open while the window is on the Launch step.
  // Leaving a launch stops the session it is running, so the click opens a
  // question instead of moving the window by itself.
  const [leaveAsk, setLeaveAsk] = useState<'session' | 'games' | null>(null)

  // The options the run in flight was started with, so a recovery adds to them
  // instead of replacing them.
  const options = useRef<RunOptions>(emptyOptions())
  // The question the window is showing, so a repaint of it is not a new one.
  const asked = useRef<string | null>(null)
  // Whether a launch is in flight. The backend refuses a second one, and a
  // refusal that painted itself over the launch already running would empty the
  // pages of the run the person is watching.
  const active = useRef(false)
  // Whether the page shown follows the run. It does until the reader opens a step
  // by hand, which is a choice a moving page would take away.
  const follow = useRef(true)
  const booted = useRef(false)
  const starting = useRef(false)
  // The screen the rail asked for while a launch was still running. The run has
  // to stop before the window leaves it, so the navigation is held here until
  // the launch reports how it ended.
  const leaving = useRef<Screen | null>(null)

  // leaveTo lands on the screen the rail asked for while a launch was running.
  // The run has ended by the time this is called, so its outcome is not what
  // the window is about any more; the destination decides what survives.
  const leaveTo = (destination: Screen) => {
    leaving.current = null
    setPrompt(null)
    setConnecting(null)
    setOutcome(null)
    setFailureSeen(false)
    setRevert(null)
    setAutoLaunch(false)
    setError(null)
    if (destination === 'games') {
      setPlan(null)
      setLog([])
    }
    setScreen(destination)
  }

  useEffect(() => {
    const off = [
      Events.On('run-log', (event) => {
        const entry = event.data as LogEntry
        setLog((previous) => {
          const next = [...previous, entry]
          // A run that talks for minutes must not turn the window into a memory
          // leak: the newest lines are what a person reads, and launcher.txt has
          // the whole narration.
          return next.length > MAX_LOG_LINES ? next.slice(next.length - MAX_LOG_LINES) : next
        })
      }),
      Events.On('run-steps', (event) => {
        const next = (event.data as { steps: LaunchStep[] }).steps ?? []
        setSteps(next)
        // The page follows the step in progress, which is the whole point of
        // having one page per action: a launch that adds hosts and certificates
        // while the screen still says "Start the server" is lying about where it
        // is. A failure pins the page there, and opening a step by hand stops
        // the following for the rest of the run.
        const running = next.find((step) => step.state === 'active')
        const failed = next.find((step) => step.state === 'failed')
        if (failed) {
          follow.current = false
          setLaunchStep(failed.id)
          return
        }
        if (follow.current && running) setLaunchStep(running.id)
      }),
      Events.On('run-spinner', (event) => {
        const data = event.data as { label: string; state: string }
        if (data.state === 'start') {
          setSpinner(data.label)
        } else {
          setSpinner(undefined)
        }
      }),
      Events.On('run-notice', (event) => {
        setNotice((event.data as { text: string }).text)
      }),
      Events.On('run-alert', (event) => {
        // The launch is still running: the failure is the dialog and the server
        // question is what stays under it, not a result page.
        setAlert((event.data as { message: string }).message)
      }),
      Events.On('dialog-request', (event) => {
        const request = event.data as PromptRequest
        // A question belongs to a page: the first time it arrives, the page that
        // asks it is the one shown, because the run waits for that answer. The
        // search repaints its rows under the same id while it waits, and a
        // repaint that also moved the page would undo every click in the rail.
        if (asked.current !== request.id) {
          asked.current = request.id
          follow.current = true
          // Both questions are the one server page: it is where one is picked
          // and where this launch's own is started.
          setLaunchStep('server')
        }
        // A question that arrives is a connection that is over: the retry of a
        // failed answer opens it over the page the dialog has to leave.
        setConnecting(null)
        setPrompt(request)
      }),
      Events.On('dialog-closed', (event) => {
        // The question was answered by the backend itself (a Stop, or the window
        // closing): the dialog has no run behind it any more, so it goes.
        const id = (event.data as { id: string }).id
        setPrompt((current) => (current && current.id === id ? null : current))
      }),
      Events.On('run-finished', () => {
        active.current = false
        // The launch is over: a dialog about a server choice it retried belongs
        // to the run that ended, and the result page has its own sentence now.
        setAlert(null)
        setConnecting(null)
        // The run is over: every page holds its final state, and where the window
        // stays is the reader's business from here on.
        follow.current = false
        void RunService.LastOutcome()
          .then((last) => {
            setSpinner(undefined)
            if (leaving.current) {
              leaveTo(leaving.current)
              return
            }
            setOutcome(last)
            setScreen('launch')
            // The screen says the sentence of the failure; the number stays in
            // the terminal, which is where a bug report reads it.
            if (!last.ok && last.exitCode !== 0) {
              setLog((previous) =>
                previous.some((entry) => entry.text.startsWith('Exit code:'))
                  ? previous
                  : [...previous, { level: 'detail', text: `Exit code: ${last.exitCode}.` }],
              )
            }
          })
          .catch((failure: unknown) => {
            // The run is over either way; without its result the window would
            // sit on the launch step forever.
            setSpinner(undefined)
            if (leaving.current) {
              leaveTo(leaving.current)
              return
            }
            setOutcome({
              ok: false,
              exitCode: 0,
              message: String(failure),
              game: false,
              path: '',
              canceled: false,
              missing: null,
              configuration: null,
              recovery: null,
            })
            setScreen('launch')
          })
      }),
    ]
    return () => off.forEach((stop) => stop())
  }, [])

  // The connecting dialog belongs to the answer that started the connection: it
  // stays while the server step works on it and goes as soon as that step
  // settles, so it is never a dialog about something that is already over.
  useEffect(() => {
    if (connecting === null) return
    const server = steps.find((step) => step.id === 'server')
    if (server && (server.state === 'done' || server.state === 'failed' || server.state === 'skipped')) {
      setConnecting(null)
    }
  }, [steps, connecting])

  useEffect(() => {
    if (booted.current) return
    booted.current = true
    void (async () => {
      try {
        const startup = await RunService.Startup()
        setVersion(startup.version)
        if (startup.kind !== 'ready') {
          setInfo(startup)
          setScreen('info')
          return
        }
        const list = (await RunService.Games()) ?? []
        setGames(list)
        // A window started with --game has already answered the first screen's
        // question: it opens that game's session instead of asking again.
        const chosen = startup.game ? list.find((entry) => entry.id === startup.game) : undefined
        if (chosen) {
          await openGame(chosen)
          return
        }
        setScreen('games')
      } catch (failure) {
        setInfo(failureState(failure))
        setScreen('info')
      }
    })()
  }, [])

  const openGame = async (selected: GameView) => {
    setGame(selected)
    setError(null)
    setResolveTarget(null)
    // A question belongs to the run that asked it: nothing of a previous one may
    // survive a change of screen, which is where a stale dialog came from.
    setPrompt(null)
    setAutoLaunch(true)
    try {
      const resolved = await RunService.Resolve(selected.id)
      setPlan(resolved)
      options.current = emptyOptions()
      setLog([])
      setNotice(null)
      setScreen('session')
    } catch (failure) {
      // The picker stays: another game may read a file this one could not, and
      // the message is what tells them apart. A failure that names a setting
      // also offers the editor at that setting.
      setPlan(null)
      setError(String(failure))
      setScreen('games')
      try {
        setResolveTarget(await RunService.ConfigurationTargetFor(selected.id))
      } catch {
        setResolveTarget(null)
      }
    }
  }

  // start carries what a recovery decided and what to say about it: a solution
  // the failure offered is a flag of this run, so the window says so while the run
  // it produced is on screen instead of leaving the next failure to explain it.
  const start = async (extra: Partial<RunOptions> = {}, memory?: string) => {
    // The Launch button and the countdown can fire together: the backend refuses
    // the second launch, and a refusal shown for a click the person did not make
    // reads as a failure of the run.
    if (!game || starting.current) return
    starting.current = true
    try {
      await launch(extra, memory)
    } finally {
      starting.current = false
    }
  }

  const launch = async (extra: Partial<RunOptions> = {}, memory?: string) => {
    if (!game || active.current) return
    active.current = true
    // A new run is a new narration: the pages follow it again.
    follow.current = true
    const runOptions = { ...emptyOptions(), ...options.current, ...extra }
    options.current = runOptions
    // A new launch is a new question of where to go: a destination held from a
    // previous run must not move this one.
    leaving.current = null
    setLog([])
    setPrompt(null)
    setConnecting(null)
    setSteps([])
    setSpinner(undefined)
    setNotice(null)
    setAlert(null)
    setMemory(memory ?? null)
    setOutcome(null)
    // A new run is a new wait: staying on the previous result does not carry
    // over to the success of this one.
    setAutoClose(true)
    setFailureSeen(false)
    setError(null)
    setConfigurationError(null)
    setScreen('launch')
    const result = await RunService.Start(game.id, runOptions)
    if (result.canceled) {
      active.current = false
      // The run was stopped or declined: the session it returns to is one the
      // person decided about, so it does not launch by itself.
      setAutoLaunch(false)
      if (leaving.current) {
        // The rail asked for another screen and canceled the launch still
        // waiting for its server question: that click is the decision, so the
        // window goes where it asked instead of back to the session.
        leaveTo(leaving.current)
        return
      }
      setScreen('session')
      setError(result.message || 'Canceled.')
      return
    }
    if (!result.ok) {
      // The run stopped or declined: the launch pages hold what it said, and the
      // failing one is where it left off.
      active.current = false
      leaving.current = null
      setOutcome(result)
      setScreen('launch')
    }
  }

  // The session step launches on its own once the countdown runs out; a run in
  // flight has already answered it, so the wait only exists on that step. An
  // error means the user just decided something (a canceled search, a declined
  // server), and a screen that relaunches itself after that would ignore them.
  const launchIn = useCountdown(
    screen === 'session' && !error && autoLaunch ? AUTO_LAUNCH_SECONDS : 0,
    () => {
      void start()
    },
  )

  // The wait is stopped by its own button, not by touching anything: reading
  // the session is not a decision about it, and a stray click that canceled the
  // launch would be a decision nobody took.
  const stopAutoLaunch = () => {
    launchIn.cancel()
    setAutoLaunch(false)
  }

  // A successful launch closes the window: the run is done and the game is what
  // the user is looking at. The wait is the window's own decision, so it is
  // stoppable like the session's: a page somebody stopped to read is not a
  // window that has to be gone. A failure never arms it, with its terminal
  // already open, because there is something to read.
  const closesIn = useCountdown(
    screen === 'launch' && outcome?.ok && autoClose ? AUTO_CLOSE_SECONDS : 0,
    () => {
      void SystemService.CloseWindow()
    },
  )

  // stay is the cancel of that wait, from its button and from Escape: the window
  // keeps the result on screen until it is closed by hand.
  const stay = () => {
    closesIn.cancel()
    setAutoClose(false)
  }

  // dismissAlert is the failure of a server choice being read. The retry waits
  // for that acknowledgement, so the question under the dialog does not start
  // its search until the person has closed it.
  const dismissAlert = () => {
    void RunService.AcknowledgeAlert()
    setAlert(null)
  }

  const stop = () => {
    void RunService.Cancel()
  }

  // answer sends a reply and hands the question's verdict back to the page. The
  // question decides whether it can act on it: a refusal keeps its page, its rows
  // and the host somebody typed, and its reason is painted next to the field. The
  // terminal keeps its own copy of that reason. An accepted answer that names a
  // host or a server also says which one it is connecting to, and that is what
  // the connecting dialog carries while the run reaches it.
  const answer = async (reply: Answer, connecting?: string): Promise<AnswerResult> => {
    if (!prompt) return { accepted: false, reason: '' }
    try {
      const result = await RunService.Answer(prompt.id, reply)
      if (result.accepted) {
        setPrompt(null)
        if (connecting) setConnecting(connecting)
      }
      return result
    } catch (failure) {
      return { accepted: false, reason: String(failure) }
    }
  }

  // recover turns one of the failure's answers into the flag of the next run, and
  // hands it the sentence of what the configuration keeps: the run that follows is
  // where that sentence has to be read, because it is the run it applies to.
  const recover = async (action: RecoverAction) => {
    const missing = outcome?.missing?.[0]
    if (!missing) return
    const memory = missing.ephemeral
    if (action === 'again') {
      // Re-running the same choice is what "search again" means: the run
      // resolves the keyword itself, so it is not an override and says nothing.
      await start()
      return
    }
    if (action === 'server') {
      // The stop is left out on purpose: the launch forces it for a single-game
      // server, and forcing it here would stop a server other games are using.
      await start({ serverStart: 'true' }, memory)
      return
    }
    if (action === 'search') {
      // "auto" as the host is the run searching again: it is the one host that
      // does not mean "connect to this one".
      await start({ serverHost: 'auto', serverStart: 'auto', serverStop: 'auto' }, memory)
      return
    }
    if (missing.kind === MissingKind.MissingClientExecutable) {
      const path = await RunService.PickClientExecutable()
      if (path) await start({ clientExe: path }, memory)
      return
    }
    const folder = await RunService.PickFolder(missing.kind)
    if (!folder) return
    if (missing.kind === MissingKind.MissingClientPath) {
      await start({ clientPath: folder }, memory)
    } else if (missing.kind === MissingKind.MissingIsolationPath) {
      await start({ isolationPath: folder }, memory)
    }
  }

  // openConfiguration starts the separate editor at the document and setting a
  // failure named. It is an action on the failure, not a change to the run: the
  // editor window is what the person uses to correct the file.
  const openConfiguration = async (configPath: string, gameID: string, field = '') => {
    try {
      await SystemService.OpenConfiguration(configPath, gameID, field)
    } catch (failure) {
      setConfigurationError(String(failure))
    }
  }

  const openFailureConfiguration = () => {
    const target = outcome?.configuration
    if (!target) return
    const mainPath =
      plan?.game.mainConfigPath ||
      game?.mainConfigPath ||
      games.find((entry) => entry.mainConfigPath)?.mainConfigPath ||
      ''
    const gameID = target.document === 'game' ? plan?.game.id ?? game?.id ?? '' : ''
    void openConfiguration(mainPath, gameID, target.field)
  }

  const openResolveConfiguration = () => {
    if (!resolveTarget) return
    const mainPath =
      game?.mainConfigPath || games.find((entry) => entry.mainConfigPath)?.mainConfigPath || ''
    const gameID = resolveTarget.document === 'game' ? game?.id ?? '' : ''
    void openConfiguration(mainPath, gameID, resolveTarget.field)
  }

  // revert puts back one part of the machine the failure named. The helper is a
  // separate process whose output goes to the run's own terminal, which is
  // already open on a failure; the answer is the sentence above its buttons.
  const runRevert = async (kind: RevertKind) => {
    setReverting(true)
    setRevert(null)
    try {
      setRevert(await RunService.Revert(kind))
    } catch (failure) {
      setRevert({ ok: false, message: String(failure) })
    } finally {
      setReverting(false)
    }
  }

  // selectLaunchPage is the rail: opening a step by hand stops the page from
  // following the run, which is what a click on a page means. A run in flight
  // owns the page the work is happening on, so its pages open only once it has
  // ended; the rail already refuses the click, and this keeps it true from here.
  const selectLaunchPage = (id: string) => {
    if (active.current) return
    follow.current = false
    setLaunchStep(id)
  }

  const backToSession = () => {
    leaving.current = null
    setOutcome(null)
    setFailureSeen(false)
    setRevert(null)
    setAutoLaunch(false)
    setScreen('session')
  }

  const backToGames = () => {
    leaving.current = null
    setScreen('games')
    setPlan(null)
    setLog([])
    setError(null)
    setOutcome(null)
    setFailureSeen(false)
    setRevert(null)
    setAutoLaunch(false)
  }

  // askLeave is the rail on the Launch step. Every navigation away from a launch
  // opens a question instead of moving the window: a run still in flight is
  // stopped by it, and a launch that has ended is asked about the session that
  // would begin instead. No keeps the page, and Yes is confirmLeave.
  const askLeave = (destination: 'session' | 'games') => {
    setLeaveAsk(destination)
  }

  // confirmLeave is the Yes of that question. A run still going is canceled like
  // Stop, and the window moves when the launch reports its end, which is what
  // tears the machine back down. A launch that has already ended has nothing to
  // stop, so its destination is taken directly.
  const confirmLeave = () => {
    const destination = leaveAsk
    setLeaveAsk(null)
    if (!destination) return
    if (outcome !== null) {
      if (destination === 'games') backToGames()
      else backToSession()
      return
    }
    leaving.current = destination
    void RunService.Cancel()
  }

  // Escape is the way back on the two steps that have one. A launch in flight
  // has no Escape: Stop cancels a run that is changing the machine, and it is a
  // button, not a keystroke away from a window that is being read. A launch that
  // has ended does have one, because there is nothing left to stop there.
  useEffect(() => {
    if (prompt) return undefined
    if (screen !== 'session' && !(screen === 'launch' && outcome !== null)) {
      return undefined
    }
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        event.preventDefault()
        if (screen === 'session') setScreen('games')
        // A success has no failure to return from, so its Escape is the Stay of
        // its countdown: the window keeps the result instead of closing.
        else if (outcome?.ok) stay()
        // Leaving a failed launch goes through the same cleanup as its "Back to
        // the session" button: the session it returns to must not re-arm the
        // countdown, or the window relaunches with the options that just failed.
        else backToSession()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [screen, prompt, outcome])

  const presentation = game ? presentationOf(game.id) : undefined

  // The launch is a group of pages: one per action the run planned, in order.
  // The page shown follows the run while it goes and stays put once it is over,
  // so any of them can be read again.
  const visibleSteps = steps.filter((step) => step.state !== 'skipped')
  const currentPage = visibleSteps.find((step) => step.id === launchStep) ?? visibleSteps[0]
  // Both kinds of question (picking a server and confirming this launch's own)
  // belong to the one server page.
  const ownedPrompt = prompt && currentPage?.id === 'server' ? prompt : null
  const failedNow = outcome !== null && !outcome.ok
  const runActive = outcome === null
  // Everything that is not a canceled run is news worth a dialog: a field that
  // cannot be used is answered next to the field, and never reaches here.
  const failureDialogOpen = failedNow && !outcome.canceled && !failureSeen && leaveAsk === null

  let content
  if (screen === 'boot') {
    content = (
      <Center mih="100vh">
        <Loader size="sm" />
      </Center>
    )
  } else if (screen === 'info' && info) {
    const title =
      info.kind === 'help'
        ? 'ageServer Launcher options'
        : info.kind === 'error'
          ? 'The window could not read its state'
          : 'The command line could not be read'
    content = (
      <Center mih="100vh" p="xl">
        <Stack maw={760} gap="md">
          <Title order={3}>{title}</Title>
          {info.message && <Text size="sm">{info.message}</Text>}
          {info.usage && (
            <Code block className="app-info-usage">
              {info.usage}
            </Code>
          )}
        </Stack>
      </Center>
    )
  } else if (screen === 'games') {
    content = (
      <LauncherShell
        active="game"
        title="Choose a game"
        subtitle="Pick the Age of Empires game this session will use."
        entries={log}
        version={version}
        configuration={<ConfigurationMenu games={games} />}
      >
        <Stack gap="sm">
          {error && (
            <Stack gap="xs">
              <InfoBar severity="error">{error}</InfoBar>
              {resolveTarget && (
                <Button variant="light" onClick={openResolveConfiguration}>
                  Open configuration
                </Button>
              )}
            </Stack>
          )}
          <GamePicker games={games} onSelect={(selected) => void openGame(selected)} />
        </Stack>
      </LauncherShell>
    )
  } else if (screen === 'session' && plan) {
    content = (
      <LauncherShell
        active="session"
        title={presentation ? presentation.title : plan.game.name}
        subtitle="Review what this launch will do before it starts."
        entries={log}
        version={version}
        configuration={<ConfigurationMenu games={games} game={plan.game} />}
        navigable={{ game: true, launch: true }}
        onSelectStep={(key) => {
          if (key === 'game') backToGames()
          else if (key === 'launch') void start()
        }}
        actions={
          <>
            <Button variant="subtle" leftSection={<IconArrowLeft size={16} />} onClick={backToGames}>
              Change game
            </Button>
            <CountdownButton
              remaining={launchIn.remaining}
              total={AUTO_LAUNCH_SECONDS}
              waitingLabel="Stop"
              waitingIcon={<IconPlayerStop size={16} />}
              idleLabel="Launch"
              idleIcon={<IconPlayerPlay size={16} />}
              onClick={() => void start()}
              onStop={stopAutoLaunch}
            />
          </>
        }
      >
        <SessionPanel plan={plan} error={error} />
      </LauncherShell>
    )
  } else if (screen === 'launch') {
    content = (
      <>
        <LauncherShell
        active="launch"
        title={currentPage ? currentPage.label : 'Launching'}
        subtitle="Follow the launch, or read any step back once it has ended."
        entries={log}
        version={version}
        configuration={<ConfigurationMenu games={games} game={plan?.game ?? game} />}
        running={runActive}
        // A failure is read in the terminal, so it is already open.
        detailsOpen={failedNow}
        launchPages={visibleSteps}
        activeLaunch={currentPage?.id}
        onSelectLaunch={selectLaunchPage}
        navigable={{ session: true, game: true }}
        onSelectStep={(key) => askLeave(key === 'game' ? 'games' : 'session')}
        actions={
          runActive ? (
            <Button
              color="red"
              variant="light"
              leftSection={<IconPlayerStop size={16} />}
              onClick={stop}
            >
              Stop
            </Button>
          ) : outcome !== null ? (
            // The way back sits where the session's own "Change game" sits, so a
            // launch that has ended — well or not — is left through the same
            // corner of the window, whatever substep is being read.
            <>
              <Button
                variant="subtle"
                leftSection={<IconArrowLeft size={16} />}
                onClick={backToSession}
              >
                Back to the session
              </Button>
              {/* A success closes by itself, and the Stay of that wait is the
                  same shape the session's own button is: the seconds it has left
                  inside the button, so the wait is read and stopped in one
                  place. */}
              {outcome.ok && autoClose && (
                <CountdownButton
                  remaining={closesIn.remaining}
                  total={AUTO_CLOSE_SECONDS}
                  waitingLabel="Stay"
                  waitingIcon={<IconX size={16} />}
                  onClick={stay}
                  onStop={stay}
                />
              )}
            </>
          ) : undefined
        }
      >
        <Stack gap="sm" className="launcher-launch-stack">
          {notice && <InfoBar severity="warning">{notice}</InfoBar>}
          {memory && <InfoBar severity="info">{memory}</InfoBar>}
          <LaunchPage
            id={currentPage?.id ?? ''}
            label={currentPage?.label ?? ''}
            hint={currentPage?.hint ?? ''}
            note={currentPage?.note ?? ''}
            state={currentPage?.state ?? 'pending'}
            prompt={ownedPrompt}
            onAnswer={answer}
            outcome={outcome}
            running={runActive}
            onRecover={(action) => void recover(action)}
            onConfigure={outcome?.configuration ? openFailureConfiguration : undefined}
            onRevert={(kind) => void runRevert(kind)}
            revert={revert}
            reverting={reverting}
            activity={spinner ?? lastStep(log)}
          />
        </Stack>
      </LauncherShell>
        <Modal
          opened={alert !== null}
          onClose={dismissAlert}
          title="The server could not be used"
          centered
          size="md"
          classNames={DIALOG_CLASS_NAMES}
          overlayProps={DIALOG_OVERLAY_PROPS}
        >
          <Stack gap="md">
            <Text size="sm">{alert}</Text>
            <Group justify="flex-end">
              <Button variant="light" onClick={dismissAlert}>
                Close
              </Button>
            </Group>
          </Stack>
        </Modal>
        <Modal
          opened={failureDialogOpen}
          onClose={() => setFailureSeen(true)}
          title="The launch stopped"
          centered
          size="md"
          classNames={DIALOG_CLASS_NAMES}
          overlayProps={DIALOG_OVERLAY_PROPS}
        >
          <Stack gap="md">
            <Text size="sm">{outcome?.message}</Text>
            <Group justify="flex-end">
              {outcome?.configuration && (
                <Button
                  variant="light"
                  onClick={() => {
                    setFailureSeen(true)
                    openFailureConfiguration()
                  }}
                >
                  Open configuration
                </Button>
              )}
              <Button variant="light" onClick={() => setFailureSeen(true)}>
                Close
              </Button>
            </Group>
          </Stack>
        </Modal>

        <Modal
          opened={leaveAsk !== null}
          onClose={() => setLeaveAsk(null)}
          title={outcome !== null ? 'Start a new session' : 'Leave the launch'}
          centered
          size="sm"
          classNames={DIALOG_CLASS_NAMES}
          overlayProps={DIALOG_OVERLAY_PROPS}
        >
          <Stack gap="md">
            {/* A run in flight is stopped by leaving it; a launch that has
                ended has nothing to stop, so the question is about the session
                that would begin instead. */}
            <Text size="sm">
              {outcome !== null
                ? 'Do you want to start a new session?'
                : 'Do you want to stop this session?'}
            </Text>
            <Group justify="flex-end">
              <Button color="red" onClick={confirmLeave}>
                Yes
              </Button>
              <Button variant="light" onClick={() => setLeaveAsk(null)}>
                No
              </Button>
            </Group>
          </Stack>
        </Modal>
        {/* The answer named a host or a server and the run is reaching it: the
            dialog says so over the page it came from, which stays as it was
            until the server step settles. */}
        <Modal
          opened={connecting !== null}
          onClose={() => undefined}
          withCloseButton={false}
          closeOnClickOutside={false}
          closeOnEscape={false}
          title="Connecting"
          centered
          size="sm"
          classNames={DIALOG_CLASS_NAMES}
          overlayProps={DIALOG_OVERLAY_PROPS}
        >
          <Group gap="sm">
            <Loader size="sm" />
            <Text size="sm">Connecting to {connecting}.</Text>
          </Group>
        </Modal>
      </>
    )
  } else {
    content = (
      <Center mih="100vh" p="xl">
        <Text>{error ?? 'Nothing to show.'}</Text>
      </Center>
    )
  }

  return (
    <>
      {content}
      <Modal
        opened={configurationError !== null}
        onClose={() => setConfigurationError(null)}
        title="Configuration could not be opened"
        centered
        size="md"
        classNames={DIALOG_CLASS_NAMES}
        overlayProps={DIALOG_OVERLAY_PROPS}
      >
        <Stack gap="md">
          <Text size="sm">{configurationError}</Text>
          <Group justify="flex-end">
            <Button variant="light" onClick={() => setConfigurationError(null)}>
              Close
            </Button>
          </Group>
        </Stack>
      </Modal>
    </>
  )
}
