import { Stack, Table, Text } from "@mantine/core";
import { InfoBar } from "@ageserver/ui";
import type { State } from "../api";
import ConfigSection from "../components/ConfigSection";

type Props = {
  state: State;
  mode: "simple" | "advanced";
};

/** A path wraps after its separators instead of in the middle of a name. */
function pathWithBreaks(value: string) {
  return value.split(/([\\/])/).map((part, index) => (
    <span key={index}>
      {part}
      {/[\\/]/.test(part) ? <wbr /> : null}
    </span>
  ));
}

export default function Apply({ state, mode }: Props) {
  const pathRows = new Set(["Game folder", "Emulator", "userData", "Launcher", "Battle server"]);
  const simple = mode === "simple";

  const officialSource =
    state.gameSource === "auto"
      ? "Automatic (official launcher finds it)"
      : state.gameSource === "steam_official"
        ? "Steam (official launcher)"
        : state.gameSource === "msstore"
          ? "Microsoft Store (official launcher)"
          : state.gameSource === "steam_wine"
            ? "Steam (Wine) — official launcher"
            : state.gameSource === "steam_crossover"
              ? "Steam (CrossOver) — official launcher"
              : null;

  const rows: Array<[string, string]> = [
    ["Game", state.gameName || "—"],
    ["Game folder", state.gameDir || officialSource || "—"],
    ["Emulator", state.useEmu ? `Goldberg in ${state.emuDir}` : "Not used (official launcher)"],
    ...(simple
      ? []
      : ([
          [
            "userData",
            state.isolation.isolate
              ? `isolated${state.isolation.folder ? ` — ${state.isolation.folder}` : ""}`
              : "shared",
          ],
          [
            "Launcher",
            state.launcher.config
              ? `${state.launcher.config}${
                  state.launcher.overrideHostsCerts
                    ? " (+--overrideHosts/--overrideCerts)"
                    : ""
                }`
              : "choose the launcher folder in the launcher step",
          ],
          ...(state.useEmu
            ? ([
                [
                  "Account",
                  state.user.accountName || state.user.accountSteamId
                    ? `${state.user.accountName || "(generated name)"} / ${state.user.accountSteamId || "(random Steam ID)"}`
                    : "defaults",
                ] as [string, string],
                [
                  "DLCs",
                  state.hasDlcs
                    ? state.unlockAll
                      ? "unlock_all"
                      : `${(state.selectedDlcs ?? []).length} selected${
                          state.dlc?.fromSteam ? " (from Steam)" : ""
                        }`
                    : "not applicable",
                ] as [string, string],
              ] as Array<[string, string]>)
            : []),
          [
            "Battle server",
            state.battleServer.enabled
              ? state.battleServer.exe || "choose the executable"
              : "not configured",
          ],
        ] as Array<[string, string]>)),
  ];
  if (simple) {
    rows.splice(3, 0, [
      "Launcher",
      state.launcher.config || "choose the launcher folder",
    ]);
  }

  return (
    <Stack gap="md" maw={900}>
      {(state.warnings ?? []).length > 0 ? (
        <InfoBar severity="warning">
          <Text size="sm">
            <strong>Before applying.</strong> {(state.warnings ?? []).join(" ")}
          </Text>
        </InfoBar>
      ) : null}

      <ConfigSection title="What will be written">
        <Table withRowBorders={false} verticalSpacing="xs" style={{ tableLayout: "fixed" }}>
          <Table.Tbody>
            {rows.map(([label, value]) => {
              const path = pathRows.has(label);
              return (
                <Table.Tr key={label}>
                  <Table.Td w={170}>
                    <Text size="xs" c="dimmed">
                      {label}
                    </Text>
                  </Table.Td>
                  <Table.Td style={{ overflow: "hidden" }}>
                    <Text
                      size="sm"
                      className={path ? "path-wrap" : undefined}
                      title={path ? value : undefined}
                    >
                      {path ? pathWithBreaks(value) : value}
                    </Text>
                  </Table.Td>
                </Table.Tr>
              );
            })}
          </Table.Tbody>
        </Table>
      </ConfigSection>
    </Stack>
  );
}
