import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { ActionIcon, Button, Group, Loader, Stack, Text } from "@mantine/core";
import {
  IconArrowLeft,
  IconArrowRight,
  IconCircleCheck,
  IconPlayerPlay,
  IconX,
} from "@tabler/icons-react";
import { Window } from "@wailsio/runtime";
import { InfoBar, ProgressLine } from "@ageserver/ui";
import { backend, describeError, type State } from "./api";
import type { Commit, Run } from "./types";
import { WizardShell } from "./components/WizardShell";
import { pageVisible } from "./pageVisibility";
import Welcome from "./pages/Welcome";
import Requirements from "./pages/Requirements";
import Game from "./pages/Game";
import LaunchBehavior from "./pages/LaunchBehavior";
import Launcher from "./pages/Launcher";
import User from "./pages/User";
import DLCs from "./pages/DLCs";
import Apply from "./pages/Apply";
import Summary from "./pages/Summary";

type Mode = "simple" | "advanced";
type PrimaryAction = "start" | "next" | "apply" | "finish";

type PageProps = {
  state: State;
  run: Run;
  commit: Commit;
  mode: Mode;
  setMode: (mode: Mode) => void;
  autoPrepareRequirements: boolean;
  onRequirementsAutoStart: () => void;
};

type PageDefinition = {
  id: string;
  title: string;
  subtitle: string;
  primary: PrimaryAction;
  render: (props: PageProps) => React.ReactNode;
};

const PAGES: PageDefinition[] = [
  {
    id: "welcome",
    title: "Set up the game, the server and the launcher",
    subtitle:
      "The assistant configures the ageServer launcher, installs the Steam emulator and verifies every download before it is used.",
    primary: "start",
    render: ({ state, mode, setMode }) => (
      <Welcome state={state} mode={mode} onModeChange={setMode} />
    ),
  },
  {
    id: "game",
    title: "Game and installation",
    subtitle:
      "Pick the game and where it is installed. The assistant only looks for the game; it never starts it.",
    primary: "next",
    render: ({ state, run, commit }) => <Game state={state} run={run} commit={commit} />,
  },
  {
    id: "requirements",
    title: "Requirements",
    subtitle:
      "What the emulator needs on this PC: the runtime, the signed release and the emulator itself. Every download is verified.",
    primary: "next",
    render: ({ state, run, autoPrepareRequirements, onRequirementsAutoStart }) => (
      <Requirements
        state={state}
        run={run}
        autoPrepare={autoPrepareRequirements}
        onAutoPrepare={onRequirementsAutoStart}
      />
    ),
  },
  {
    id: "launcher",
    title: "ageServer launcher",
    subtitle: "The launcher that starts the game, and the arguments it is given.",
    primary: "next",
    render: ({ state, commit }) => <Launcher state={state} commit={commit} />,
  },
  {
    id: "behavior",
    title: "Launch behavior",
    subtitle:
      "When and how the launch finds a server, what it may change on this PC, and the optional battle server.",
    primary: "next",
    render: ({ state, commit }) => <LaunchBehavior state={state} commit={commit} />,
  },
  {
    id: "user",
    title: "Account",
    subtitle: "The [user::general] values the emulator reads. Every field is optional.",
    primary: "next",
    render: ({ state, commit }) => <User state={state} commit={commit} />,
  },
  {
    id: "dlcs",
    title: "DLCs",
    subtitle:
      "The DLCs your Steam account owns, read from Steam, or ticked by hand.",
    primary: "next",
    render: ({ state, run, commit }) => <DLCs state={state} run={run} commit={commit} />,
  },
  {
    id: "apply",
    title: "Review and apply",
    subtitle:
      "Applying writes the emulator folder and the launcher's configuration. Existing files are backed up to a timestamped .bak first.",
    primary: "apply",
    render: ({ state, mode }) => <Apply state={state} mode={mode} />,
  },
  {
    id: "summary",
    title: "Done",
    subtitle:
      "The configuration was applied. Nothing has been started yet — run the launcher when you are ready.",
    primary: "finish",
    render: ({ state, commit }) => <Summary state={state} commit={commit} />,
  },
];

const PRIMARY_LABELS: Record<PrimaryAction, string> = {
  start: "Start",
  next: "Next",
  apply: "Apply",
  finish: "Finish",
};

/** AUTO_APPLY_SECONDS is the wait the simple setup gives before writing. */
const AUTO_APPLY_SECONDS = 10;

/** requirementsReady is a complete Requirements page for the simple setup. */
function requirementsReady(state: State | null): boolean {
  if (!state) {
    return false;
  }
  const requirements = state.requirements;
  const runtimeReady =
    !requirements.vc.required || requirements.vc.meetsMinimum || requirements.vcPostponed;
  return Boolean(requirements.fullRelease && requirements.emulator && runtimeReady);
}

export default function App() {
  const [state, setState] = useState<State | null>(null);
  const [page, setPage] = useState(0);
  const [mode, setMode] = useState<Mode>("simple");
  const [busy, setBusy] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [autoApplyFailed, setAutoApplyFailed] = useState(false);
  const [applySeconds, setApplySeconds] = useState(AUTO_APPLY_SECONDS);
  const [autoStepPercent, setAutoStepPercent] = useState(0);
  // A detected game fills the Game step by itself, but the user still has to
  // open the page to see which game was chosen.
  const [gameVisited, setGameVisited] = useState(false);
  // The simple flow prepares the requirements once per wizard session. Coming
  // back must not restart a failed download; the page's manual buttons remain.
  const [requirementsAutoStarted, setRequirementsAutoStarted] = useState(false);
  const applyFired = useRef(false);
  const applying = useRef(false);
  // A different setup mode starts a different run: Game has to be seen again
  // before it can be marked done.
  const startedMode = useRef<Mode | null>(null);
  // A page the simple flow filled once is not forced forward again when the
  // user revisits it.
  const requirementsAutoNavigated = useRef(false);
  const modeInitialized = useRef(false);

  useEffect(() => {
    backend
      .State()
      .then(setState)
      .catch((failure) => setError(describeError(failure)));
  }, []);

  // Reopening the assistant should show the mode the last run used, not always
  // the simple card. Only the first state load seeds it: changing the card on
  // Welcome stays a local choice until Start records it.
  useEffect(() => {
    if (!state || modeInitialized.current) {
      return;
    }
    modeInitialized.current = true;
    if (state.mode === "simple" || state.mode === "advanced") {
      setMode(state.mode);
    }
  }, [state]);

  const fail = useCallback((failure: unknown) => {
    setError(describeError(failure));
  }, []);

  /** run wraps a backend call in the busy state and the error reporting. */
  const run = useCallback<Run>(
    async (label, action) => {
      setBusy(label);
      setError(null);
      try {
        const next = await action();
        setState(next);
        return next;
      } catch (failure) {
        fail(failure);
        // A failed action can still have completed part of its work, such as
        // the emulator download after the release failed. Reload the state so
        // the page shows what did happen; the original error stays visible.
        try {
          setState(await backend.State());
        } catch {
          // Keep the error from the action.
        }
        return null;
      } finally {
        setBusy(null);
      }
    },
    [fail],
  );

  /** commit lets a page report a refused value without the global spinner. */
  const commit = useCallback<Commit>(
    async (action) => {
      try {
        setState(await action());
        setError(null);
      } catch (failure) {
        fail(failure);
      }
    },
    [fail],
  );

  const markRequirementsAutoStarted = useCallback(() => {
    setRequirementsAutoStarted(true);
  }, []);

  const visiblePages = useMemo(() => {
    if (!state) {
      return [];
    }
    const steps = state.steps ?? [];
    return PAGES.flatMap((definition) => {
      if (!pageVisible(definition.id, state, mode)) {
        return [];
      }
      // Visible pages are not always contiguous with the backend's catalog
      // (the simple setup hides pages), so match by id instead of position.
      const step = steps.find((entry) => entry.id === definition.id);
      return step ? [{ definition, step }] : [];
    });
  }, [state, mode]);

  useEffect(() => {
    setPage((currentPage) => Math.min(currentPage, Math.max(0, visiblePages.length - 1)));
  }, [visiblePages.length]);

  const steps = visiblePages.map((entry, index) => {
    if (entry.definition.id === "game" && !gameVisited && entry.step.state === "done") {
      return { ...entry.step, state: index === page ? "active" : "pending" };
    }
    return entry.step;
  });
  const current = visiblePages[page]?.step;
  const definition = visiblePages[page]?.definition ?? PAGES[0];
  const canAdvance = current
    ? (current.state === "done" || current.state === "skipped") &&
      (definition.id !== "game" || gameVisited)
    : false;

  useEffect(() => {
    if (definition.id === "game") {
      setGameVisited(true);
    }
  }, [definition.id]);
  // "Done" is the applied summary; before Apply it is still the summary page.
  const summaryPending = definition.id === "summary" && state?.summary.applied === false;
  const title = summaryPending ? "Summary" : definition.title;
  const subtitle = summaryPending
    ? "What has been applied, and what to run now. Nothing has been started."
    : definition.subtitle;

  /** applyNow writes the configuration and moves to the summary. */
  const applyNow = useCallback(async () => {
    if (applying.current) {
      return;
    }
    applying.current = true;
    try {
      const next = await run("Writing the configuration…", () => backend.Apply());
      if (next) {
        setPage((currentPage) => currentPage + 1);
      } else {
        setAutoApplyFailed(true);
      }
    } finally {
      applying.current = false;
    }
  }, [run]);

  const automaticApply =
    mode === "simple" &&
    definition.id === "apply" &&
    state?.summary.applied === false &&
    !autoApplyFailed;

  // A new page starts a fresh review: the simple setup may apply it again.
  useEffect(() => {
    setAutoApplyFailed(false);
    setApplySeconds(AUTO_APPLY_SECONDS);
    applyFired.current = false;
  }, [page]);

  // The automatic waits are drawn in the footer's shared progress line, so
  // every timer in the window has the same bar as the downloads.
  useEffect(() => {
    if (!automaticApply) {
      return;
    }
    setApplySeconds(AUTO_APPLY_SECONDS);
    const timer = window.setInterval(
      () => setApplySeconds((value) => Math.max(0, value - 1)),
      1000,
    );
    return () => window.clearInterval(timer);
  }, [automaticApply, page]);

  useEffect(() => {
    if (!automaticApply || applySeconds > 0 || applyFired.current) {
      return;
    }
    applyFired.current = true;
    void applyNow();
  }, [automaticApply, applySeconds, applyNow]);

  // The simple setup does not wait for Next on the requirements page it
  // filled itself. DLCs are deliberately not automatic: the account has to be
  // read from Steam first.
  const simpleRequirementsStep =
    mode === "simple" &&
    definition.id === "requirements" &&
    busy === null &&
    requirementsReady(state) &&
    !requirementsAutoNavigated.current;

  useEffect(() => {
    if (!simpleRequirementsStep) {
      return;
    }
    const target = page;
    const timer = window.setTimeout(
      () => {
        requirementsAutoNavigated.current = true;
        setPage((currentPage) =>
          currentPage === target
            ? Math.min(visiblePages.length - 1, currentPage + 1)
            : currentPage,
        );
      },
      800,
    );
    return () => window.clearTimeout(timer);
  }, [simpleRequirementsStep, page, visiblePages.length]);

  const automaticStepDuration = simpleRequirementsStep ? 800 : 0;
  const automaticStepLabel = simpleRequirementsStep
    ? "Requirements are complete; continuing automatically…"
    : "";

  useEffect(() => {
    if (automaticStepDuration === 0) {
      setAutoStepPercent(0);
      return;
    }
    setAutoStepPercent(100);
    const started = Date.now();
    const progressTimer = window.setInterval(() => {
      const remaining = Math.max(0, automaticStepDuration - (Date.now() - started));
      setAutoStepPercent((remaining / automaticStepDuration) * 100);
    }, 50);
    return () => window.clearInterval(progressTimer);
  }, [automaticStepDuration, page]);

  // An official launcher leaves the emulator-only steps with no work. Move
  // past them when the footer's Next would otherwise ask the user to confirm
  // pages that are already skipped.
  const nextPageIndex = (from: number) => {
    let next = from + 1;
    while (next < visiblePages.length - 1) {
      const entry = visiblePages[next];
      const emulatorOnly =
        entry.definition.id === "requirements" ||
        entry.definition.id === "user" ||
        entry.definition.id === "dlcs";
      if (state?.useEmu !== false || !emulatorOnly || entry.step.state !== "skipped") {
        break;
      }
      next++;
    }
    return Math.min(visiblePages.length - 1, next);
  };

  const primaryDisabled =
    busy !== null ||
    (definition.primary === "next" && (page >= visiblePages.length - 1 || !canAdvance));

  // beginRun enters the selected mode. A Welcome card is only a choice until
  // the run starts, so the rail asks for this too: leaving for Game must not
  // open the previous mode's pages under the new run's step list.
  const beginRun = useCallback(async () => {
    const next = await run("Opening the assistant…", () => backend.Begin(mode));
    if (!next) {
      return;
    }
    if (startedMode.current !== mode) {
      startedMode.current = mode;
      setGameVisited(false);
    }
    setRequirementsAutoStarted(false);
    requirementsAutoNavigated.current = false;
    setPage(1);
  }, [mode, run]);

  const primary = async () => {
    switch (definition.primary) {
      case "start": {
        await beginRun();
        break;
      }
      case "apply":
        await applyNow();
        break;
      case "finish": {
        if (state?.startLauncher) {
          try {
            await backend.StartLauncher();
          } catch (failure) {
            fail(failure);
            return;
          }
        }
        void Window.Close();
        break;
      }
      default:
        if (definition.id === "requirements") {
          requirementsAutoNavigated.current = true;
        }
        setPage((currentPage) => nextPageIndex(currentPage));
    }
  };

  const pages = useMemo(() => {
    if (!state) {
      return [];
    }
    return visiblePages.map((entry) =>
      entry.definition.render({
        state,
        run,
        commit,
        mode,
        setMode,
        autoPrepareRequirements: !requirementsAutoStarted,
        onRequirementsAutoStart: markRequirementsAutoStarted,
      }),
    );
  }, [state, run, commit, visiblePages, mode, requirementsAutoStarted, markRequirementsAutoStarted]);

  if (!state) {
    return (
      <Stack align="center" justify="center" h="100vh" gap="sm">
        <Loader />
        <Text size="sm" c="dimmed">
          Opening the assistant…
        </Text>
        {error ? <InfoBar severity="error">{error}</InfoBar> : null}
      </Stack>
    );
  }

  const primaryLabel =
    definition.primary === "apply" && automaticApply
      ? busy !== null || applySeconds === 0
        ? "Applying…"
        : `Apply in ${applySeconds}s`
      : PRIMARY_LABELS[definition.primary];

  // The wait before the simple setup writes is drawn inside the Apply button,
  // the way the launcher draws its own countdown: the bar empties behind the
  // label, so the footer keeps one row.
  const applyCountdown =
    busy === null && automaticApply ? (applySeconds / AUTO_APPLY_SECONDS) * 100 : null;

  const stepProgress =
    busy === null && automaticStepDuration > 0
      ? { label: automaticStepLabel, percent: autoStepPercent }
      : null;

  const footer = (
    <Stack gap="xs">
      {stepProgress ? (
        <ProgressLine label={stepProgress.label} percent={stepProgress.percent} />
      ) : null}
      <Group justify="space-between">
        <div>
          {page > 0 ? (
            <Button
              variant="default"
              leftSection={<IconArrowLeft size={16} />}
              disabled={busy !== null}
              onClick={() => setPage(Math.max(0, page - 1))}
            >
              Back
            </Button>
          ) : null}
        </div>
        <Group gap="sm">
          {busy ? (
            <span className="wizard-busy">
              <Loader size="xs" />
              <Text size="xs" c="dimmed">
                {busy}
              </Text>
            </span>
          ) : null}
          <Button
            className={applyCountdown === null ? undefined : "wizard-apply-countdown-button"}
            onClick={() => void primary()}
            disabled={primaryDisabled}
            rightSection={
              definition.primary === "next" || definition.primary === "start" ? (
                <IconArrowRight size={16} />
              ) : definition.primary === "finish" ? (
                <IconCircleCheck size={16} />
              ) : (
                <IconPlayerPlay size={16} />
              )
            }
          >
            {applyCountdown === null ? null : (
              <span
                className="wizard-apply-countdown"
                style={{ width: `${applyCountdown}%` }}
                aria-hidden="true"
              />
            )}
            {primaryLabel}
          </Button>
        </Group>
      </Group>
    </Stack>
  );

  return (
    <WizardShell
      steps={steps}
      page={page}
      canAdvance={canAdvance}
      onSelect={(index) => {
        // The mode chosen on Welcome is not in effect until the run begins.
        // A rail jump to the first step starts it, or the Game page would
        // keep the previous mode's installation sources.
        if (page === 0 && index === 1 && state.mode !== mode) {
          void beginRun();
          return;
        }
        if (index <= page || (index === page + 1 && canAdvance)) {
          setPage(index);
        }
      }}
      title={title}
      subtitle={subtitle}
      version={state.version}
      footer={footer}
    >
      {error ? (
        <Group gap="xs" align="flex-start" wrap="nowrap" mb="md">
          <div style={{ flex: 1, minWidth: 0 }}>
            <InfoBar severity="error">{error}</InfoBar>
          </div>
          <ActionIcon
            variant="subtle"
            color="gray"
            aria-label="Dismiss the error"
            onClick={() => setError(null)}
          >
            <IconX size={16} />
          </ActionIcon>
        </Group>
      ) : null}
      {pages[page]}
    </WizardShell>
  );
}
