import { useEffect, useState } from "react";
import { Badge, Button, Group, Stack, Switch, Text } from "@mantine/core";
import {
  IconCheck,
  IconCloudDownload,
  IconDownload,
  IconKey,
  IconRefresh,
  IconShieldCheck,
} from "@tabler/icons-react";
import { InfoBar, ProgressLine, SectionHeading, SettingCard } from "@ageserver/ui";
import {
  backend,
  formatBytes,
  onBackendEvent,
  type ErrorEvent,
  type ProgressEvent,
  type State,
} from "../api";
import type { Run } from "../types";

type Props = {
  state: State;
  run: Run;
};

export default function Requirements({ state, run }: Props) {
  const [progress, setProgress] = useState<Record<string, ProgressEvent>>({});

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
  const prepare = async (force: boolean) => {
    setProgress({});
    await run(force ? "Downloading again…" : "Downloading and verifying…", () =>
      backend.Prepare(force),
    );
    // The bars are for a download in progress: the cards keep the verified
    // versions and paths after it finishes, and a failure must not leave a
    // full bar behind either.
    setProgress({});
  };

  const releaseProgress = progress["release"];
  const emulatorProgress = progress["emulator"];
  const vcProgress = progress["vc"];

  return (
    <Stack gap="md" maw={900}>
      <SettingCard
        icon={<IconDownload size={18} />}
        title="Microsoft Visual C++ Redistributable"
        description={`The runtime the emulator and this repository's DLLs load with. Minimum version ${vc.minimum}.`}
        value={
          vc.required
            ? vc.meetsMinimum
              ? vc.version || "ready"
              : vc.installed
                ? "too old"
                : "missing"
            : "not needed"
        }
        control={
          <Badge color={vc.required ? (vc.meetsMinimum ? "teal" : "red") : "gray"} variant="light">
            {vc.required ? (vc.meetsMinimum ? "ready" : vc.installed ? "too old" : "missing") : "not needed"}
          </Badge>
        }
      >
        {vc.required ? (
          <Stack gap="sm">
            <Group gap="sm">
              <Button
                variant="light"
                leftSection={<IconDownload size={16} />}
                onClick={() => void run("Downloading the redistributable…", () => backend.DownloadVC())}
              >
                Download the installer
              </Button>
              <Button
                variant="light"
                color="teal"
                disabled={!requirements.vcInstaller}
                leftSection={<IconShieldCheck size={16} />}
                onClick={() => void run("Starting the installer…", () => backend.InstallVC())}
              >
                Run it elevated
              </Button>
              <Button
                variant="subtle"
                leftSection={<IconRefresh size={16} />}
                onClick={() => void run("Checking the runtime…", () => backend.RefreshVC())}
              >
                Check again
              </Button>
            </Group>
            <ProgressLine
              percent={vcProgress?.percent !== undefined && vcProgress.percent >= 0 ? vcProgress.percent : undefined}
            />
            {requirements.vcInstaller ? (
              <Text size="xs" c="dimmed" className="path-preview">
                {requirements.vcInstaller}
              </Text>
            ) : null}
            {!vc.meetsMinimum ? (
              <Switch
                label="Continue without the runtime (the DLLs may fail to load)"
                checked={requirements.vcPostponed}
                onChange={(event) => {
                  void run("Recording the decision…", () => backend.PostponeVC(event.currentTarget.checked));
                }}
              />
            ) : null}
          </Stack>
        ) : null}
      </SettingCard>

      <SettingCard
        icon={<IconCloudDownload size={18} />}
        title="Full release of this repository"
        description="The DLLs, verified with the release's OpenPGP signature and SHA-256."
        value={full ? full.version : "not downloaded"}
        control={
          <Badge color={full ? "teal" : "gray"} variant="light">
            {full ? "verified" : "pending"}
          </Badge>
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
          ) : null}
          <Group gap="sm">
            <Button leftSection={<IconCloudDownload size={16} />} onClick={() => void prepare(false)}>
              {full ? "Look for a newer release" : "Download and verify"}
            </Button>
            {full || emulator ? (
              <Button variant="subtle" onClick={() => void prepare(true)}>
                Force a new download
              </Button>
            ) : null}
          </Group>
          <DownloadProgress progress={releaseProgress} />
        </Stack>
      </SettingCard>

      <SettingCard
        icon={<IconKey size={18} />}
        title="Goldberg emulator (gbe_fork)"
        description="The latest emu-win-release asset, preferring the VS2022 build (the one that also runs on Windows 7)."
        value={emulator ? emulator.tag : "not downloaded"}
        control={
          <Badge color={emulator ? "teal" : "gray"} variant="light">
            {emulator ? "verified" : "pending"}
          </Badge>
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
            </Stack>
          ) : null}
          <DownloadProgress progress={emulatorProgress} />
          <Text size="xs" c="dimmed">
            The emulator has no GPG signature. The assistant also checks the asset digest the release
            publishes, when it publishes one.
          </Text>
        </Stack>
      </SettingCard>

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
    </Stack>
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
