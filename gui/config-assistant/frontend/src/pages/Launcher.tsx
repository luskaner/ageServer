import { useEffect, useState } from "react";
import { Badge, Button, Group, Stack, Text } from "@mantine/core";
import { IconRefresh } from "@tabler/icons-react";
import { InfoBar, PathPickerInput } from "@ageserver/ui";
import { backend, describeError, type State } from "../api";
import ConfigSection from "../components/ConfigSection";
import type { Commit } from "../types";

type Props = {
  state: State;
  commit: Commit;
};

export default function Launcher({ state, commit }: Props) {
  const [root, setRoot] = useState(state.launcher.root);
  const [candidates, setCandidates] = useState<string[]>([]);
  const [browseError, setBrowseError] = useState<string | null>(null);

  useEffect(() => setRoot(state.launcher.root), [state.launcher.root]);

  const launcher = state.launcher;
  // A launcher folder is only usable once its game document is known. The
  // assistant finds it in the full archive; the picker is the fallback.
  const configured = Boolean(launcher.config);
  // The folder can be found before a game is chosen: its document is only
  // known once the game is selected, so the path is shown without asking for
  // it again.
  const found = launcher.detected;
  // "UNKNOWN" is how the launcher reports a version it cannot read; the
  // badge would otherwise upper-case it into "VUNKNOWN".
  const version = launcher.version.replace(/^v/i, "");
  const knownVersion = version !== "" && version.toLowerCase() !== "unknown";

  const find = async () => {
    setBrowseError(null);
    try {
      const found = await backend.LauncherCandidates();
      setCandidates(found ?? []);
      if (!found || found.length === 0) {
        setBrowseError(
          "No ageServer launcher was found in ./launcher, ../launcher or ../../launcher. Pick its folder by hand.",
        );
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
      <ConfigSection title="Launcher folder">
        {browseError ? (
          <InfoBar severity="error">
            <Text size="sm">{browseError}</Text>
          </InfoBar>
        ) : null}

        <Stack gap="md">
          {configured || found ? (
            <Stack gap={6}>
              <Text size="xs" c="dimmed">
                The launcher is required and will be configured; choose another folder only to
                use a different installation.
              </Text>
              <Group align="flex-end" gap="sm" wrap="nowrap">
                <Text size="sm" className="path-preview" style={{ flex: 1, minWidth: 0 }}>
                  {launcher.root}
                </Text>
                <Button variant="light" onClick={() => void pickRoot()}>
                  Change folder
                </Button>
              </Group>
            </Stack>
          ) : (
            <Stack gap={4}>
              <Text size="xs" c="dimmed">
                The launcher is required. It was not found in ./launcher, ../launcher or
                ../../launcher next to the assistant; choose its folder.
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
          )}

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

          {configured ? (
            <Stack gap={4}>
              <Group gap={6} wrap="wrap">
                <Text size="sm">Configuration:</Text>
                <Text size="sm" className="path-preview">
                  {launcher.config}
                </Text>
              </Group>
              <Group gap={6}>
                <Text size="sm">Launcher version:</Text>
                {knownVersion ? (
                  <Badge variant="light" tt="none">
                    v{version}
                  </Badge>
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
          ) : found ? (
            <Text size="xs" c="dimmed">
              Choose a game in the previous step to read its configuration.
            </Text>
          ) : (
            <Text size="xs" c="dimmed">
              A launcher folder has not been found or chosen yet.
            </Text>
          )}

        </Stack>
      </ConfigSection>
    </Stack>
  );
}
