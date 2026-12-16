import { useEffect, useRef, useState } from "react";
import { Badge, Group, Select, Stack, Text, UnstyledButton } from "@mantine/core";
import { IconTerminal2 } from "@tabler/icons-react";
import {
  AutoManualCard,
  CheckboxSettingCard,
  InfoBar,
  PathPickerInput,
  SettingCard,
} from "@ageserver/ui";
import { backend, describeError, type State } from "../api";
import ConfigSection from "../components/ConfigSection";
import { RadioRow } from "../components/RadioRow";
import { normalizeGeneral, type General } from "../components/GeneralFields";
import type { Commit } from "../types";

type Props = {
  state: State;
  commit: Commit;
};

/**
 * The one page for what the launch does with the network: finding or starting
 * an ageServer, the changes it may make on this PC, and the optional
 * battle-server-manager. The duplicated internet and log switches of the old
 * Server and Connection pages live here once.
 */
export default function LaunchBehavior({ state, commit }: Props) {
  const loaded = state.general.loaded;
  const config = normalizeGeneral(state.general.config);
  const issues = config.issues;
  const error = (field: string) =>
    issues.find((issue) => issue.field === field && issue.severity === "error")?.message;
  const warning = (field: string) =>
    issues.find((issue) => issue.field === field && issue.severity === "warning")?.message;
  const save = (partial: Partial<General>) =>
    commit(async () => backend.SetGeneral({ ...config, ...partial } as never));

  const battleServer = state.battleServer;
  const [managerDir, setManagerDir] = useState(battleServer.managerDir);
  const [exe, setExe] = useState(battleServer.exe);
  const exeRef = useRef(battleServer.exe);
  const [browseError, setBrowseError] = useState<string | null>(null);

  useEffect(() => setManagerDir(battleServer.managerDir), [battleServer.managerDir]);
  useEffect(() => {
    setExe(battleServer.exe);
    exeRef.current = battleServer.exe;
  }, [battleServer.exe]);

  const saveBattle = (enabled: boolean, dir: string, executable: string) =>
    commit(() => backend.SetBattleServer(enabled, dir, executable));

  // The switch changes `exe` and then asks for a save in the same event, before
  // React has re-rendered: the ref is what makes the new value reach the save.
  const updateExe = (value: string) => {
    setExe(value);
    exeRef.current = value;
  };
  const saveExe = () => saveBattle(true, managerDir, exeRef.current);

  const pickManager = async (): Promise<string> => {
    setBrowseError(null);
    try {
      const path = await backend.BrowseFolder("Select the battle-server-manager folder");
      if (path) {
        setManagerDir(path);
        await saveBattle(true, path, exeRef.current);
      }
    } catch (failure) {
      setBrowseError(describeError(failure));
    }
    return "";
  };

  const pickExe = async (): Promise<string> => {
    setBrowseError(null);
    try {
      return await backend.BrowseFile("Select the game's BattleServer.exe");
    } catch (failure) {
      setBrowseError(describeError(failure));
      return "";
    }
  };

  return (
    <Stack gap="md" maw={900}>
      {!loaded ? (
        <InfoBar severity="info">
          Choose the ageServer launcher folder before this step: its configuration is read from
          that installation.
        </InfoBar>
      ) : (
        <>
          <ConfigSection
            title="Server"
            description="What the launch does when no server answers on the LAN."
          >
            <Stack gap={6}>
              <RadioRow
                selected={config.start === "auto"}
                title="Automatic"
                description="Start a server only when the LAN is empty."
                onClick={() => void save({ start: "auto" })}
              />
              <RadioRow
                selected={config.start === "true"}
                title="Always"
                description="Start this launch's own server."
                onClick={() => void save({ start: "true" })}
              />
              <RadioRow
                selected={config.start === "false"}
                title="Never"
                description="Connect to a server the launch has to find."
                onClick={() => void save({ start: "false" })}
              />
            </Stack>

            <Stack gap={0} mt="md">
              <SettingCard
                variant="inline"
                title="Stop the server"
                description="Automatic stops only a server this launcher started."
                field="stop"
                error={error("stop")}
                control={
                  <Select
                    data={[
                      { value: "auto", label: "Automatic" },
                      { value: "true", label: "Always" },
                      { value: "false", label: "Never" },
                    ]}
                    value={config.stop}
                    onChange={(next) => void save({ stop: next ?? config.stop })}
                    aria-label="Stop the server"
                    w={180}
                  />
                }
              />
              <CheckboxSettingCard
                variant="inline"
                title="Auto-select the only server found"
                description="When exactly one server answers, use it without asking."
                checked={config.singleAutoSelect}
                onChange={(checked) => void save({ singleAutoSelect: checked })}
                field="singleAutoSelect"
                error={error("singleAutoSelect")}
              />
              <CheckboxSettingCard
                variant="inline"
                title="Start without confirmation"
                description="Start the server without asking for confirmation."
                checked={config.startWithoutConfirmation}
                onChange={(checked) => void save({ startWithoutConfirmation: checked })}
                field="startWithoutConfirmation"
              />
            </Stack>
          </ConfigSection>

          <ConfigSection
            title="This PC and the network"
            description="What the launch may change on this PC, and how it reaches the Internet."
          >
            <Stack gap={0}>
              <SettingCard
                variant="inline"
                title="Certificates and hosts"
                description={
                  state.launcher.certificateMode === "emulator"
                    ? "Goldberg supplies the certificate and hosts through the launcher's override arguments; neither is written to Windows."
                    : config.canTrustInPc === "false"
                      ? "The launcher leaves the hosts file and the certificate store unchanged."
                      : "The launcher writes the hosts entry and trusts the server certificate in the system store; Local requires administrator rights."
                }
                field="canTrustInPc"
                error={error("canTrustInPc")}
                warning={warning("canTrustInPc")}
                control={
                  <Select
                    data={[
                      ...(state.useEmu
                        ? [{ value: "emulator", label: "Emulator (Goldberg)" }]
                        : []),
                      { value: "auto", label: "System: automatic" },
                      { value: "local", label: "System: this PC" },
                      { value: "user", label: "System: this user" },
                      { value: "false", label: "System: leave unchanged" },
                    ]}
                    value={state.launcher.certificateMode}
                    onChange={(next) =>
                      next && void commit(() => backend.SetCertificateMode(next))
                    }
                    aria-label="Certificates and hosts"
                    w={220}
                  />
                }
              />
              <CheckboxSettingCard
                variant="inline"
                title="Allow the launcher to reach the internet"
                description="Only to look up the official domains; static domains work without it."
                checked={config.canUseInternet}
                onChange={(checked) => void save({ canUseInternet: checked })}
                field="canUseInternet"
              />
              <CheckboxSettingCard
                variant="inline"
                title="Write a log file"
                description="Useful when the launch fails."
                checked={config.log}
                onChange={(checked) => void save({ log: checked })}
                field="log"
              />
              {state.useEmu ? (
                <Text size="xs" c="dimmed" mt="sm">
                  The Goldberg launcher uses the userData answer from <strong>Game</strong>. It is
                  applied automatically, so it is not asked again here.
                </Text>
              ) : (
                <CheckboxSettingCard
                  variant="inline"
                  title="Isolate the game profile"
                  description="Keeps the profile apart from the real one. On Windows the launcher derives the base folder."
                  checked={state.isolation.isolate}
                  onChange={(checked) =>
                    void commit(() =>
                      backend.SetIsolation(
                        checked,
                        state.isolation.auto,
                        state.isolation.base,
                      ),
                    )
                  }
                />
              )}
            </Stack>
          </ConfigSection>
        </>
      )}

      <ConfigSection
        title="Battle server"
        description="Optionally let the launcher run the battle-server-manager, and point it at the game's BattleServer.exe."
      >
        {browseError ? (
          <InfoBar severity="error">
            <Text size="sm">{browseError}</Text>
          </InfoBar>
        ) : null}

        {!battleServer.enabled ? (
          <Text size="xs" c="dimmed">
            The launcher keeps whatever battle-server-manager settings its configuration already
            has.
          </Text>
        ) : null}

        <CheckboxSettingCard
          variant="inline"
          title="Run the battle-server-manager with the game"
          description="Optional. The manager finds BattleServer.exe automatically or uses the path you choose."
          checked={battleServer.enabled}
          onChange={(checked) => void saveBattle(checked, managerDir, exeRef.current)}
        />

        {battleServer.enabled ? (
          <Stack gap="md" mt="md">
            {battleServer.issue ? (
              <InfoBar severity="error">
                <Text size="sm">{battleServer.issue}</Text>
              </InfoBar>
            ) : null}

            <Stack gap={4}>
              <Text size="sm" fw={600}>
                Manager folder
              </Text>
              <Text size="xs" c="dimmed">
                The folder that holds battle-server-manager, usually next to the launcher.
              </Text>
              <div
                onBlur={(event) => {
                  if (!event.currentTarget.contains(event.relatedTarget as Node | null)) {
                    void saveBattle(true, managerDir, exe);
                  }
                }}
              >
                <PathPickerInput
                  value={managerDir}
                  onChange={setManagerDir}
                  picker={pickManager}
                  ariaLabel="battle-server-manager folder"
                  placeholder="No battle-server-manager folder selected"
                />
              </div>
            </Stack>

          </Stack>
        ) : null}
      </ConfigSection>

      {battleServer.enabled ? (
        <ConfigSection
          title="Executable"
          description="The BattleServer.exe the manager starts. Automatic resolves it at runtime; choose the path by hand to override it."
        >
          <Stack gap="md">
            <AutoManualCard
              variant="inline"
              icon={<IconTerminal2 size={20} stroke={1.6} />}
              title="BattleServer.exe"
              description="Automatic resolves it at runtime: Steam and Xbox (Windows); AoM: RT, AoE IV, and DoW: DE use the AoE II: DE battle server."
              field="Executable.Path"
              value={exe}
              onChange={updateExe}
              onCommit={saveExe}
              automaticContent={
                <Text size="xs" c="dimmed">
                  The manager searches Steam and Xbox (Windows). AoM: RT, AoE IV, and DoW: DE use
                  the AoE II: DE battle server.
                </Text>
              }
            >
              {({ value }) => (
                <div
                  onBlur={(event) => {
                    if (!event.currentTarget.contains(event.relatedTarget as Node | null)) {
                      saveExe();
                    }
                  }}
                >
                  <PathPickerInput
                    value={value}
                    onChange={updateExe}
                    picker={pickExe}
                    onSelect={saveExe}
                    ariaLabel="BattleServer.exe"
                    placeholder="Path to BattleServer.exe"
                  />
                </div>
              )}
            </AutoManualCard>

            <Stack gap={6}>
              <Text size="sm" fw={600}>
                Detected on this PC
              </Text>
              <Text size="xs" c="dimmed">
                Pick one of the BattleServer.exe files the manager can use right now, or keep
                Automatic.
              </Text>
              {(battleServer.candidates ?? []).map((candidate) => (
                <UnstyledButton
                  key={candidate.path}
                  className={`row-button${exe === candidate.path ? " selected-row" : ""}`}
                  onClick={() => {
                    updateExe(candidate.path);
                    saveBattle(true, managerDir, candidate.path);
                  }}
                >
                  <Group gap={6} wrap="wrap">
                    <Badge size="xs" variant="light">
                      {candidate.gameName}
                    </Badge>
                    <Badge size="xs" variant="outline" color="gray">
                      {candidate.source}
                    </Badge>
                  </Group>
                  <Text size="xs" c="dimmed" className="path-preview">
                    {candidate.path}
                  </Text>
                </UnstyledButton>
              ))}
              {(battleServer.candidates ?? []).length === 0 ? (
                <Text size="xs" c="dimmed">
                  No BattleServer.exe was detected in the installed games.
                </Text>
              ) : null}
            </Stack>

            {battleServer.configPath ? (
              <Group gap="sm">
                <Text size="xs" c="dimmed">
                  Manager document:
                </Text>
                <Text size="xs" c="dimmed" className="path-preview">
                  {battleServer.configPath}
                </Text>
              </Group>
            ) : null}
          </Stack>
        </ConfigSection>
      ) : null}
    </Stack>
  );
}
