import { useEffect, useRef, useState } from "react";
import { Badge, Button, Group, Stack, Text } from "@mantine/core";
import {
  IconCheck,
  IconCloudDownload,
  IconDownload,
  IconKey,
  IconRefresh,
  IconShieldCheck,
  IconShieldPlus,
} from "@tabler/icons-react";
import { InfoBar, ProgressLine, SectionHeading, SettingCard, WinUICheckbox } from "@ageserver/ui";
import {
  backend,
  describeError,
  formatBytes,
  onBackendEvent,
  type DefenderInfo,
  type ErrorEvent,
  type ProgressEvent,
  type State,
} from "../api";
import ConfigSection from "../components/ConfigSection";
import type { Run } from "../types";

type Props = {
  state: State;
  run: Run;
  autoPrepare: boolean;
  onAutoPrepare: () => void;
};

type Tone = "ready" | "pending" | "waiting" | "error";

const COLORS: Record<Tone, string> = {
  ready: "teal",
  pending: "yellow",
  waiting: "gray",
  error: "red",
};

function StatusBadge({ tone, children }: { tone: Tone; children: React.ReactNode }) {
  return (
    <Badge radius="xl" size="sm" variant="filled" color={COLORS[tone]}>
      {children}
    </Badge>
  );
}

function DownloadProgress({ progress }: { progress?: ProgressEvent }) {
  if (!progress) {
    return null;
  }
  if (progress.percent !== undefined && progress.percent >= 0) {
    return (
      <ProgressLine
        percent={progress.percent}
        label={`${formatBytes(progress.done)} of ${formatBytes(progress.total)} (${progress.percent}%)`}
      />
    );
  }
  if (progress.done) {
    return <ProgressLine label={`${formatBytes(progress.done)} downloaded…`} />;
  }
  return null;
}

export default function Requirements({ state, run, autoPrepare, onAutoPrepare }: Props) {
  const [progress, setProgress] = useState<Record<string, ProgressEvent>>({});
  const [working, setWorking] = useState(false);
  const workingRef = useRef(false);
  const started = useRef(false);
  const simple = state.mode === "simple";
  const windows = state.hostOs === "Windows";
  const [defender, setDefender] = useState<DefenderInfo | null>(null);
  const [defenderChecked, setDefenderChecked] = useState(false);
  const [defenderBusy, setDefenderBusy] = useState(false);
  const [defenderError, setDefenderError] = useState<string | null>(null);

  // The emulator files are written from this page, so the antivirus exclusion
  // is offered here instead of on the welcome page.
  useEffect(() => {
    if (!simple || !windows || !state.useEmu) {
      setDefender(null);
      setDefenderChecked(false);
      return;
    }
    let live = true;
    setDefenderChecked(false);
    backend
      .DefenderStatus()
      .then((info) => {
        if (live) {
          setDefender(info);
        }
      })
      .catch(() => undefined)
      .finally(() => {
        if (live) {
          setDefenderChecked(true);
        }
      });
    return () => {
      live = false;
    };
  }, [simple, windows, state.useEmu]);

  const addExclusion = async () => {
    setDefenderBusy(true);
    setDefenderError(null);
    try {
      setDefender(await backend.AddDefenderExclusion());
    } catch (failure) {
      setDefenderError(describeError(failure));
    } finally {
      setDefenderBusy(false);
    }
  };

  useEffect(() => {
    const offs = [
      onBackendEvent<ProgressEvent>("prepare-progress", (data) =>
        setProgress((current) => ({ ...current, [data.phase]: data })),
      ),
      onBackendEvent<ProgressEvent>("vc-progress", (data) =>
        setProgress((current) => ({ ...current, vc: data })),
      ),
      // A failed download leaves its last percentage behind; clear it so a
      // full bar does not sit next to "not downloaded".
      onBackendEvent<ErrorEvent>("prepare-error", () => setProgress({})),
    ];
    return () => offs.forEach((off) => off());
  }, []);

  const requirements = state.requirements;
  const vc = requirements.vc;
  const full = requirements.fullRelease;
  const emulator = requirements.emulator;
  const releaseProgress = progress["release"];
  const emulatorProgress = progress["emulator"];
  const vcProgress = progress["vc"];

  // One download at a time: a second click, or the automatic run racing the
  // buttons, must not start the same prerequisite again.
  const beginWork = () => {
    if (workingRef.current) {
      return false;
    }
    workingRef.current = true;
    setWorking(true);
    return true;
  };

  const endWork = () => {
    workingRef.current = false;
    setWorking(false);
  };

  // The simple setup downloads and installs everything it can by itself; the
  // page is a status list, not a set of decisions.
  async function installRuntime() {
    if (!beginWork()) {
      return;
    }
    setProgress({});
    try {
      const downloaded = await run("Downloading the runtime…", () => backend.DownloadVC());
      if (downloaded?.requirements.vcInstaller) {
        await run("Installing the runtime…", () => backend.InstallVC());
      }
    } finally {
      setProgress({});
      endWork();
    }
  }

  async function downloadRuntime() {
    if (!beginWork()) {
      return;
    }
    setProgress({});
    try {
      await run("Downloading the redistributable…", () => backend.DownloadVC());
    } finally {
      setProgress({});
      endWork();
    }
  }

  async function installDownloadedRuntime() {
    if (!beginWork()) {
      return;
    }
    setProgress({});
    try {
      await run("Starting the installer…", () => backend.InstallVC());
    } finally {
      setProgress({});
      endWork();
    }
  }

  async function refreshRuntime() {
    if (!beginWork()) {
      return;
    }
    try {
      await run("Checking the runtime…", () => backend.RefreshVC());
    } finally {
      endWork();
    }
  }

  const prepareRelease = async (force = false) => {
    if (!beginWork()) {
      return;
    }
    setProgress({});
    try {
      await run(force ? "Downloading the release again…" : "Downloading the release…", () =>
        backend.PrepareFullRelease(force),
      );
    } finally {
      setProgress({});
      endWork();
    }
  };

  const prepareEmulator = async (force = false) => {
    if (!beginWork()) {
      return;
    }
    setProgress({});
    try {
      await run(force ? "Downloading the emulator again…" : "Downloading the emulator…", () =>
        backend.PrepareEmulator(force),
      );
    } finally {
      setProgress({});
      endWork();
    }
  };

  // Windows Defender has to confirm the archive folder is excluded before the
  // simple flow downloads the emulator on its own. Without that confirmation
  // the automatic run waits; the page's manual Download buttons stay available.
  const defenderBlocksAuto =
    simple &&
    windows &&
    state.useEmu &&
    (!defenderChecked ||
      !defender?.supported ||
      (defender.active && !defender.excluded));

  useEffect(() => {
    // The window decides whether the simple flow may still start this page on
    // its own; a second visit leaves the manual controls in charge.
    if (!simple || !state.useEmu || !autoPrepare || started.current || defenderBlocksAuto) {
      return;
    }
    started.current = true;
    onAutoPrepare();
    const automatic = async () => {
      if (!beginWork()) {
        return;
      }
      try {
        if (!state.requirements.fullRelease || !state.requirements.emulator) {
          const next = await run("Downloading and verifying…", () => backend.Prepare(false));
          if (!next) {
            return;
          }
        }
        const latest = await backend.State().catch(() => null);
        if (!latest) {
          return;
        }
        const runtime = latest.requirements.vc;
        if (runtime.required && !runtime.meetsMinimum && !latest.requirements.vcPostponed) {
          const downloaded = await run("Downloading the runtime…", () => backend.DownloadVC());
          if (!downloaded?.requirements.vcInstaller) {
            return;
          }
          await run("Installing the runtime…", () => backend.InstallVC());
        }
      } finally {
        setProgress({});
        endWork();
      }
    };
    void automatic();
  }, [autoPrepare, defenderBlocksAuto, simple, state.useEmu]);

  if (!state.useEmu) {
    return (
      <Stack gap="md" maw={900}>
        <InfoBar severity="info">
          <Text size="sm">
            The official launcher is selected, so the Goldberg emulator, its runtime and its DLLs
            are not downloaded. Go back to <strong>Game</strong> and choose a detected installation
            to use the emulator.
          </Text>
        </InfoBar>
      </Stack>
    );
  }

  const vcTone: Tone = !vc.required
    ? "waiting"
    : vc.meetsMinimum
      ? "ready"
      : vc.installed
        ? "error"
        : "pending";
  const runtimeReady = !vc.required || vc.meetsMinimum || requirements.vcPostponed;

  const defenderNotice = simple && state.useEmu ? (
    <InfoBar severity="warning">
      <Stack gap={6}>
        <Text size="sm">
          {windows ? "Windows SmartScreen or your antivirus" : "Your antivirus"} may block the
          emulator. It is recommended to add{" "}
          <span className="path-preview">{state.archiveRoot || "the full archive folder"}</span> as
          an exception.
        </Text>
        {windows && !defenderChecked ? (
          <Text size="xs" c="dimmed">
            Checking Windows Defender before the automatic download…
          </Text>
        ) : null}
        {windows && defenderChecked && !defender?.supported ? (
          <Text size="xs" c="yellow.5">
            Windows Defender could not be checked. The automatic download is paused; you can
            add the folder manually or use the Download buttons below.
          </Text>
        ) : null}
        {windows && defender?.active && !defender.excluded ? (
          <Group gap="sm" wrap="wrap">
            <Button
              size="compact-sm"
              variant="light"
              leftSection={<IconShieldPlus size={16} />}
              loading={defenderBusy}
              onClick={() => void addExclusion()}
            >
              Add the folder as an exclusion
            </Button>
            <Text size="xs" c="dimmed">
              Windows asks for administrator rights.
            </Text>
          </Group>
        ) : null}
        {defender?.excluded ? (
          <Text size="xs" c="dimmed">
            Windows Defender already excludes this folder.
          </Text>
        ) : null}
        {defender?.restricted && !defender.excluded ? (
          <Text size="xs" c="dimmed">
            Windows does not show the exclusion list to a standard user; the assistant
            verifies the folder during the elevated add.
          </Text>
        ) : null}
        {defenderError ? (
          <Text size="xs" c="red">
            {defenderError}
          </Text>
        ) : null}
      </Stack>
    </InfoBar>
  ) : null;

  if (simple) {
    return (
            <Stack gap="md" maw={820}>
        {defenderNotice}
        <ConfigSection title="What the emulator needs">
          <Stack gap={0}>
            <SettingCard
              variant="inline"
              title="Microsoft Visual C++ runtime"
              description={
                vc.required
                  ? `The runtime the emulator loads with. Minimum version ${vc.minimum}.`
                  : "Not needed on this system."
              }
              control={
                !vc.required ? (
                  <StatusBadge tone="waiting">not needed</StatusBadge>
                ) : runtimeReady ? (
                  <StatusBadge tone="ready">ready</StatusBadge>
                ) : (
                  <Button
                    size="compact-sm"
                    variant="light"
                    disabled={working}
                    leftSection={<IconShieldCheck size={16} />}
                    onClick={() => void installRuntime()}
                  >
                    Install the runtime
                  </Button>
                )
              }
            >
              <DownloadProgress progress={vcProgress} />
            </SettingCard>

            <SettingCard
              variant="inline"
              title="Full release"
              description="This repository's DLLs, verified before they are used."
              control={
                full ? (
                  <StatusBadge tone="ready">ready</StatusBadge>
                ) : (
                  <Button
                    size="compact-sm"
                    variant="light"
                    disabled={working}
                    leftSection={<IconCloudDownload size={16} />}
                    onClick={() => void prepareRelease()}
                  >
                    Download
                  </Button>
                )
              }
            >
              <DownloadProgress progress={releaseProgress} />
            </SettingCard>

            <SettingCard
              variant="inline"
              title="Steam emulator (Goldberg)"
              description="The loader and the emulator DLLs for Steam installations."
              control={
                emulator ? (
                  <StatusBadge tone="ready">ready</StatusBadge>
                ) : (
                  <Button
                    size="compact-sm"
                    variant="light"
                    disabled={working}
                    leftSection={<IconKey size={16} />}
                    onClick={() => void prepareEmulator()}
                  >
                    Download
                  </Button>
                )
              }
            >
              <DownloadProgress progress={emulatorProgress} />
            </SettingCard>
          </Stack>
        </ConfigSection>
      </Stack>
    );
  }

  return (
    <Stack gap="md" maw={900}>
      {(state.warnings ?? []).length > 0 ? (
        <InfoBar severity="warning">
          <SectionHeading level="section">Notes</SectionHeading>
          <Stack gap={4} mt={4}>
            {(state.warnings ?? []).map((warning, index) => (
              <Text size="sm" key={index}>
                {warning}
              </Text>
            ))}
          </Stack>
        </InfoBar>
      ) : null}

      <SettingCard
        icon={<IconDownload size={18} />}
        title="Microsoft Visual C++ Redistributable"
        description={`The runtime the emulator and this repository's DLLs load with. Minimum version ${vc.minimum}.`}
        control={
          vc.required ? (
            <Group gap="sm" wrap="nowrap">
              <StatusBadge tone={vcTone}>
                {vcTone === "ready" ? "ready" : vcTone === "error" ? "too old" : "missing"}
              </StatusBadge>
              <Button
                variant="default"
                size="compact-sm"
                disabled={working}
                leftSection={<IconRefresh size={14} />}
                onClick={() => void refreshRuntime()}
              >
                Check again
              </Button>
            </Group>
          ) : (
            <StatusBadge tone="waiting">not needed</StatusBadge>
          )
        }
      >
        {vc.required ? (
          <Stack gap="sm">
            <Group gap="sm">
              <Button
                variant="light"
                disabled={working}
                leftSection={<IconDownload size={16} />}
                onClick={() => void downloadRuntime()}
              >
                Download the installer
              </Button>
              <Button
                variant="light"
                color="teal"
                disabled={working || !requirements.vcInstaller}
                leftSection={<IconShieldCheck size={16} />}
                onClick={() => void installDownloadedRuntime()}
              >
                Run it elevated
              </Button>
            </Group>
            <DownloadProgress progress={vcProgress} />
            {requirements.vcInstaller ? (
              <Text size="xs" c="dimmed" className="path-preview">
                {requirements.vcInstaller}
              </Text>
            ) : null}
            {!vc.meetsMinimum ? (
              <WinUICheckbox
                label="Continue without the runtime (the DLLs may fail to load)"
                disabled={working}
                checked={requirements.vcPostponed}
                onChange={(checked) => {
                  void run("Recording the decision…", () => backend.PostponeVC(checked));
                }}
              />
            ) : null}
          </Stack>
        ) : null}
      </SettingCard>

      <SettingCard
        icon={<IconCloudDownload size={18} />}
        title="Full release of this repository"
        description="The DLLs, verified before they are used."
        control={
          <Group gap="sm" wrap="nowrap">
            <StatusBadge tone={full ? "ready" : "pending"}>
              {full ? "ready" : "pending"}
            </StatusBadge>
            <Button size="compact-sm" disabled={working} onClick={() => void prepareRelease()}>
              {full ? "Look for a newer release" : "Download and verify"}
            </Button>
          </Group>
        }
      >
        <Stack gap="sm">
          {full ? (
            <Stack gap={4}>
              <Group gap={6}>
                <IconCheck size={16} color="var(--mantine-color-teal-4)" />
                <Text size="sm">Signature and hashes verified.</Text>
                {full.offline ? (
                  <Badge color="yellow" variant="light">
                    cache
                  </Badge>
                ) : null}
              </Group>
              <Text size="xs" c="dimmed" className="path-preview">
                {full.zipPath}
              </Text>
            </Stack>
          ) : (
            <Text size="xs" c="dimmed">
              Not downloaded yet. Downloading verifies the signature and the SHA-256 before
              anything is used.
            </Text>
          )}
          {full ? (
            <Group>
              <Button
                variant="subtle"
                size="compact-sm"
                disabled={working}
                onClick={() => void prepareRelease(true)}
              >
                Force a new download
              </Button>
            </Group>
          ) : null}
          <DownloadProgress progress={releaseProgress} />
        </Stack>
      </SettingCard>

      <SettingCard
        icon={<IconKey size={18} />}
        title="Goldberg emulator (gbe_fork)"
        description="The latest emu-win-release asset, preferring the VS2022 build (the one that also runs on Windows 7)."
        control={
          <Group gap="sm" wrap="nowrap">
            <StatusBadge tone={emulator ? "ready" : "waiting"}>
              {emulator ? "ready" : "waiting"}
            </StatusBadge>
            {!emulator ? (
              <Button size="compact-sm" disabled={working} onClick={() => void prepareEmulator()}>
                Download and verify
              </Button>
            ) : null}
          </Group>
        }
      >
        <Stack gap="sm">
          {emulator ? (
            <Stack gap={4}>
              <Text size="xs" c="dimmed" className="path-preview">
                SHA-256 {emulator.sha256}
              </Text>
              <Text size="xs" c="dimmed">
                {emulator.digestVerified
                  ? "The digest published by the release matches."
                  : "The emulator is not signed; the hash above was recorded for the next run."}
              </Text>
              {emulator.offline ? (
                <Badge color="yellow" variant="light">
                  cache
                </Badge>
              ) : null}
              <Group>
                <Button
                  variant="subtle"
                  size="compact-sm"
                  disabled={working}
                  onClick={() => void prepareEmulator(true)}
                >
                  Force a new download
                </Button>
              </Group>
            </Stack>
          ) : (
            <Text size="xs" c="dimmed">
              Downloaded from the verified release.
            </Text>
          )}
          <DownloadProgress progress={emulatorProgress} />
          <Text size="xs" c="dimmed">
            The emulator has no GPG signature. The assistant also checks the asset digest the
            release publishes, when it publishes one.
          </Text>
        </Stack>
      </SettingCard>

    </Stack>
  );
}
