import { Card, Group, Radio, Stack, Text } from "@mantine/core";
import { IconBrandWindows, IconDeviceDesktop, IconBrandUbuntu } from "@tabler/icons-react";
import { InfoBar } from "@ageserver/ui";
import { backend, type State } from "../api";
import type { Run } from "../types";

type Props = {
  state: State;
  run: Run;
};

export default function Target({ state, run }: Props) {
  const windows = state.targetOs === "windows";
  return (
    <Stack gap="md" maw={860}>
      <Radio.Group
        value={state.targetOs}
        onChange={(value) => {
          void run("Choosing the target system…", () => backend.SelectTargetOS(value));
        }}
      >
        <Stack gap="sm">
          <Card withBorder className="app-card" p="md">
            <Group wrap="nowrap" align="flex-start">
              <Radio value="windows" mt={4} />
              <Stack gap={4}>
                <Group gap={6}>
                  <IconBrandWindows size={18} />
                  <Text fw={600}>Windows</Text>
                  {state.targetOs === "windows" ? (
                    <Text size="xs" c="dimmed">
                      selected
                    </Text>
                  ) : null}
                </Group>
                <Text size="xs" c="dimmed">
                  A native install. The emulator, the DLLs and the launcher live in Windows paths,
                  and the Microsoft Visual C++ Redistributable is checked.
                </Text>
              </Stack>
            </Group>
          </Card>

          <Card withBorder className="app-card" p="md">
            <Group wrap="nowrap" align="flex-start">
              <Radio value="unix" mt={4} />
              <Stack gap={4}>
                <Group gap={6}>
                  <IconBrandUbuntu size={18} />
                  <Text fw={600}>Unix (Linux and macOS)</Text>
                </Group>
                <Text size="xs" c="dimmed">
                  The game runs inside a Wine or Proton prefix. The userData folder has to be given
                  explicitly when the profile is isolated, because the launcher cannot derive it.
                </Text>
              </Stack>
            </Group>
          </Card>
        </Stack>
      </Radio.Group>

      <InfoBar severity="info">
        <Group gap={6} wrap="nowrap" align="flex-start">
          <IconDeviceDesktop size={16} style={{ flexShrink: 0, marginTop: 2 }} />
          <Text size="sm">
            <strong>This machine.</strong> The assistant runs on {state.hostOs}.{" "}
            {state.targetIsHost
              ? "The target is this machine, so folders and permissions are checked for real."
              : "The target is another system, so the paths you type are checked for shape only."}
          </Text>
        </Group>
      </InfoBar>

      {windows ? (
        <InfoBar severity="warning">
          <Text size="sm">
            <strong>Windows 7 and 8.x are not supported.</strong> The DLLs in this repository are
            built with the v145 toolset and the VS2026 emulator needs the 14.50 redistributable,
            which does not exist for Windows 7 or 8.x. The assistant can still prepare the files,
            but the game will not load them there.
          </Text>
        </InfoBar>
      ) : null}
    </Stack>
  );
}
