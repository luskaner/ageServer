import { useCallback, useEffect, useMemo, useState } from "react";
import { Button, Group, Loader, Stack, Text } from "@mantine/core";
import { IconArrowLeft, IconArrowRight } from "@tabler/icons-react";
import { InfoBar, LoadingOverlay } from "@ageserver/ui";
import { backend, describeError, type State } from "./api";
import type { Commit, Run } from "./types";
import { WizardShell } from "./components/WizardShell";
import Welcome from "./pages/Welcome";
import Target from "./pages/Target";
import Requirements from "./pages/Requirements";
import Game from "./pages/Game";
import Launcher from "./pages/Launcher";
import User from "./pages/User";
import DLCs from "./pages/DLCs";
import Apply from "./pages/Apply";
import Summary from "./pages/Summary";

type PageDefinition = {
  id: string;
  title: string;
  subtitle: string;
  render: (state: State, run: Run, commit: Commit, next: () => void) => React.ReactNode;
};

const PAGES: PageDefinition[] = [
  {
    id: "welcome",
    title: "Configure the emulator for your game",
    subtitle:
      "This assistant prepares the Goldberg emulator and the ageServer launcher, and verifies every download before using it.",
    render: (state, run, _commit, next) => (
      <Welcome state={state} run={run} next={next} />
    ),
  },
  {
    id: "target",
    title: "Target system",
    subtitle: "Where will the game run? This decides how paths are written and checked.",
    render: (state, run) => <Target state={state} run={run} />,
  },
  {
    id: "requirements",
    title: "Requirements",
    subtitle: "The runtime the binaries load with, the signed archive with the DLLs and the emulator.",
    render: (state, run) => <Requirements state={state} run={run} />,
  },
  {
    id: "game",
    title: "Game and folders",
    subtitle: "Which game will the emulator serve? The assistant only looks for it; it never starts it.",
    render: (state, run, commit) => <Game state={state} run={run} commit={commit} />,
  },
  {
    id: "launcher",
    title: "ageServer launcher",
    subtitle: "Optionally configure the launcher that starts the emulated game.",
    render: (state, run, commit) => <Launcher state={state} run={run} commit={commit} />,
  },
  {
    id: "user",
    title: "Account",
    subtitle: "The [user::general] values the emulator reads. Every field is optional.",
    render: (state, _run, commit) => <User state={state} commit={commit} />,
  },
  {
    id: "dlcs",
    title: "DLCs",
    subtitle: "The content you own and have installed. Only mark what your license covers.",
    render: (state, _run, commit) => <DLCs state={state} commit={commit} />,
  },
  {
    id: "apply",
    title: "Apply",
    subtitle: "The assistant writes the emulator folder and, when asked, the launcher's configuration.",
    render: (state, run, _commit, next) => <Apply state={state} run={run} next={next} />,
  },
  {
    id: "summary",
    title: "Summary",
    subtitle: "What changed, and what to run now. The assistant has not started anything.",
    render: (state) => <Summary state={state} />,
  },
];

export default function App() {
  const [state, setState] = useState<State | null>(null);
  const [page, setPage] = useState(0);
  const [busy, setBusy] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    backend
      .State()
      .then(setState)
      .catch((failure) => setError(describeError(failure)));
  }, []);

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

  const steps = state?.steps ?? [];
  const current = steps[page];
  const canAdvance = current ? current.state === "done" || current.state === "skipped" : false;
  const definition = PAGES[page] ?? PAGES[0];

  const pages = useMemo(() => {
    if (!state) {
      return [];
    }
    return PAGES.map((entry) =>
      entry.render(state, run, commit, () => setPage((currentPage) => Math.min(PAGES.length - 1, currentPage + 1))),
    );
  }, [state, run, commit]);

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

  const footer = (
    <Group justify="space-between">
      <Button
        variant="default"
        leftSection={<IconArrowLeft size={16} />}
        disabled={page === 0 || busy !== null}
        onClick={() => setPage(Math.max(0, page - 1))}
      >
        Back
      </Button>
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
          rightSection={<IconArrowRight size={16} />}
          disabled={page >= pages.length - 1 || busy !== null || !canAdvance}
          onClick={() => setPage(Math.min(pages.length - 1, page + 1))}
        >
          Next
        </Button>
      </Group>
    </Group>
  );

  return (
    <>
      <WizardShell
        steps={steps}
        page={page}
        onSelect={setPage}
        title={definition.title}
        subtitle={definition.subtitle}
        version={state.version}
        targetName={state.targetName}
        footer={footer}
      >
        {error ? (
          <Stack gap="sm" mb="md">
            <InfoBar severity="error">{error}</InfoBar>
          </Stack>
        ) : null}
        {pages[page]}
      </WizardShell>
      <LoadingOverlay opened={busy !== null} label={busy ?? "Working…"} />
    </>
  );
}
