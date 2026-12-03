import { useEffect, useState } from "react";
import { Badge, Button, Card, Group, Stack, Text } from "@mantine/core";
import { IconAlertTriangle, IconRefresh } from "@tabler/icons-react";
import {
  InfoBar,
  PathPickerInput,
  SectionHeading,
  SwitchSettingCard,
} from "@ageserver/ui";
import { backend, describeError, type State } from "../api";
import type { Commit, Run } from "../types";

type Props = {
  state: State;
  run: Run;
  commit: Commit;
};

export default function Launcher({ state, run, commit }: Props) {
  const [root, setRoot] = useState(state.launcher.root);
  const [candidates, setCandidates] = useState<string[]>([]);
  const [browseError, setBrowseError] = useState<string | null>(null);

  useEffect(() => setRoot(state.launcher.root), [state.launcher.root]);

  const launcher = state.launcher;

  const find = async () => {
    setBrowseError(null);
    try {
      const found = await backend.LauncherCandidates();
      setCandidates(found ?? []);
      if (!found || found.length === 0) {
        setBrowseError("No ageServer launcher was found. Pick its folder by hand.");
      }
    } catch (failure) {
      setBrowseError(describeError(failure));
    }
  };

  const pickRoot = async (): Promise<string> => {
    setBrowseError(null);
    try {
      const path = await backend.BrowseFolder("Select the ageServer launcher folder");
      if (path) {
        setRoot(path);
        await commit(() => backend.SetLauncher(path));
      }
    } catch (failure) {
      setBrowseError(describeError(failure));
    }
    return "";
  };

  return (
    <Stack gap="md" maw={900}>
      <SwitchSettingCard
        title="Do not configure the launcher"
        description="The emulator configuration is still written."
        checked={launcher.skipped}
        onChange={(checked) => void run("Saving the answer…", () => backend.SkipLauncher(checked))}
      />

      {!launcher.skipped ? (
        <Card withBorder className="app-card">
          <SectionHeading level="section" spaced>
            Launcher folder
          </SectionHeading>
          <Stack gap="md" mt="xs">
            <Stack gap={4}>
              <Text size="xs" c="dimmed">
                The folder that holds the launcher executable and its config.
              </Text>
              <Group align="flex-end" gap="sm" wrap="nowrap">
                <div
                  style={{ flex: 1, minWidth: 0 }}
                  onBlur={(event) => {
                    if (!event.currentTarget.contains(event.relatedTarget as Node | null)) {
                      void commit(() => backend.SetLauncher(root));
                    }
                  }}
                >
                  <PathPickerInput
                    value={root}
                    onChange={setRoot}
                    picker={pickRoot}
                    ariaLabel="Launcher folder"
                    placeholder="No launcher folder selected"
                  />
                </div>
                <Button variant="light" onClick={() => void find()} leftSection={<IconRefresh size={16} />}>
                  Find
                </Button>
              </Group>
            </Stack>

            {candidates.length > 0 ? (
              <Stack gap={4}>
                {candidates.map((candidate) => (
                  <Button
                    key={candidate}
                    variant="subtle"
                    size="compact-sm"
                    justify="flex-start"
                    className="path-preview"
                    onClick={() => {
                      setRoot(candidate);
                      void commit(() => backend.SetLauncher(candidate));
                    }}
                  >
                    {candidate}
                  </Button>
                ))}
              </Stack>
            ) : null}

            {launcher.config ? (
              <Stack gap={4}>
                <Group gap={6} wrap="wrap">
                  <Text size="sm">Configuration:</Text>
                  <Text size="sm" className="path-preview">
                    {launcher.config}
                  </Text>
                </Group>
                <Group gap={6}>
                  <Text size="sm">Launcher version:</Text>
                  {launcher.version ? (
                    <Badge variant="light">v{launcher.version}</Badge>
                  ) : (
                    <Badge variant="light" color="gray">
                      unknown
                    </Badge>
                  )}
                  {launcher.detected ? (
                    <Badge variant="light" color="teal">
                      detected
                    </Badge>
                  ) : null}
                </Group>
              </Stack>
            ) : (
              <Text size="xs" c="dimmed">
                A folder has not been chosen yet.
              </Text>
            )}

            {launcher.root ? (
              <Stack gap="sm">
                <SwitchSettingCard
                  title="Add --overrideHosts and --overrideCerts"
                  description="Needs launcher 1.8.0 or newer."
                  checked={launcher.overrideHostsCerts}
                  onChange={(checked) =>
                    void commit(() => backend.SetLauncherArgs(checked, launcher.sigKey))
                  }
                />
                <SwitchSettingCard
                  title="Add --sigkey-der"
                  description="Needs launcher 1.9.0 or newer. The AgeFakeSignKey DLL only matters with this argument."
                  checked={launcher.sigKey}
                  onChange={(checked) =>
                    void commit(() => backend.SetLauncherArgs(launcher.overrideHostsCerts, checked))
                  }
                />
                {launcher.version && !launcher.detected ? (
                  <InfoBar severity="warning">
                    <Group gap={6} wrap="nowrap" align="flex-start">
                      <IconAlertTriangle size={16} style={{ flexShrink: 0, marginTop: 2 }} />
                      <Text size="sm">
                        The arguments are not applied when the launcher's version is unknown: edit
                        its version file first, then return here.
                      </Text>
                    </Group>
                  </InfoBar>
                ) : null}
              </Stack>
            ) : null}
          </Stack>
        </Card>
      ) : null}

      {!launcher.skipped && browseError ? (
        <InfoBar severity="error">
          <Group gap={6} wrap="nowrap" align="flex-start">
            <IconAlertTriangle size={16} style={{ flexShrink: 0, marginTop: 2 }} />
            <Text size="sm">{browseError}</Text>
          </Group>
        </InfoBar>
      ) : null}
    </Stack>
  );
}
