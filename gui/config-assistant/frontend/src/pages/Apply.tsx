import { Button, Card, Group, Stack, Table, Text } from "@mantine/core";
import { IconAlertTriangle, IconPlayerPlay } from "@tabler/icons-react";
import { InfoBar, SectionHeading } from "@ageserver/ui";
import { backend, type State } from "../api";
import type { Run } from "../types";

type Props = {
  state: State;
  run: Run;
  next: () => void;
};

export default function Apply({ state, run, next }: Props) {
  const rows: Array<[string, string]> = [
    ["Target", `${state.targetName}${state.targetIsHost ? " (this machine)" : " (remote)"}`],
    ["Game", state.gameName || "—"],
    ["Game folder", state.gameDir || "—"],
    ["Emulator folder", state.emuDir],
    [
      "userData",
      state.isolation.isolate
        ? `isolated${state.isolation.folder ? ` — ${state.isolation.folder}` : ""}`
        : "shared",
    ],
    [
      "Launcher",
      state.launcher.skipped
        ? "not configured"
        : state.launcher.config
          ? `${state.launcher.config}${
              state.launcher.overrideHostsCerts || state.launcher.sigKey
                ? ` (+${[
                    state.launcher.overrideHostsCerts ? "--overrideHosts/--overrideCerts" : "",
                    state.launcher.sigKey ? "--sigkey-der" : "",
                  ]
                    .filter(Boolean)
                    .join(", ")})`
                : ""
            }`
          : "choose a folder in the launcher step",
    ],
    [
      "Account",
      state.user.accountName || state.user.accountSteamId
        ? `${state.user.accountName || "(default name)"} / ${state.user.accountSteamId || "(default Steam ID)"}`
        : "defaults",
    ],
    [
      "DLCs",
      state.hasDlcs
        ? state.unlockAll
          ? "unlock_all"
          : `${(state.selectedDlcs ?? []).length} selected`
        : "not applicable",
    ],
  ];

  return (
    <Stack gap="md" maw={900}>
      <Card withBorder className="app-card">
        <SectionHeading level="section" spaced>
          What will be written
        </SectionHeading>
        <Table withRowBorders={false} verticalSpacing="xs" mt="xs">
          <Table.Tbody>
            {rows.map(([label, value]) => (
              <Table.Tr key={label}>
                <Table.Td w={170}>
                  <Text size="xs" c="dimmed">
                    {label}
                  </Text>
                </Table.Td>
                <Table.Td>
                  <Text
                    size="sm"
                    className={
                      label === "Game folder" || label === "Emulator folder" || label === "Launcher"
                        ? "path-preview"
                        : undefined
                    }
                  >
                    {value}
                  </Text>
                </Table.Td>
              </Table.Tr>
            ))}
          </Table.Tbody>
        </Table>
      </Card>

      {(state.warnings ?? []).length > 0 ? (
        <InfoBar severity="warning">
          <Group gap={6} wrap="nowrap" align="flex-start">
            <IconAlertTriangle size={16} style={{ flexShrink: 0, marginTop: 2 }} />
            <Text size="sm">
              <strong>Before applying.</strong> {(state.warnings ?? []).join(" ")}
            </Text>
          </Group>
        </InfoBar>
      ) : null}

      <Group>
        <Button
          leftSection={<IconPlayerPlay size={18} />}
          onClick={async () => {
            const nextState = await run("Writing the configuration…", () => backend.Apply());
            if (nextState) {
              next();
            }
          }}
        >
          Apply configuration
        </Button>
        <Text size="xs" c="dimmed">
          Existing files are copied to a timestamped .bak first.
        </Text>
      </Group>

      {state.logPath ? (
        <Text size="xs" c="dimmed">
          Log: <span className="path-preview">{state.logPath}</span>
        </Text>
      ) : null}
    </Stack>
  );
}
