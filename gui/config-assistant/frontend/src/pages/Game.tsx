import { useEffect, useState } from "react";
import {
  Badge,
  Button,
  Group,
  SegmentedControl,
  Stack,
  Text,
  TextInput,
  UnstyledButton,
} from "@mantine/core";
import { IconRefresh } from "@tabler/icons-react";
import { InfoBar, PathPickerInput, WinUICheckbox } from "@ageserver/ui";
import { backend, describeError, type State } from "../api";
import ConfigSection from "../components/ConfigSection";
import { RadioRow } from "../components/RadioRow";
import type { Commit, Run } from "../types";

type Props = {
  state: State;
  run: Run;
  commit: Commit;
};

export default function Game({ state, run, commit }: Props) {
  const [gameDir, setGameDir] = useState(state.gameDir);
  const [emuDir, setEmuDir] = useState(state.emuDir);
  const [base, setBase] = useState(state.isolation.base);
  const [browseError, setBrowseError] = useState<string | null>(null);

  useEffect(() => setGameDir(state.gameDir), [state.gameDir]);
  useEffect(() => setEmuDir(state.emuDir), [state.emuDir]);
  useEffect(() => setBase(state.isolation.base), [state.isolation.base]);

  const isolation = state.isolation;
  const hostWindows = state.hostOs === "Windows";
  const optional = (state.dlls ?? []).filter((dll) => !dll.required);
  const selectedGame = (state.games ?? []).find((game) => game.id === state.gameId);
  // The simple setup only configures Steam installations: the emulator is
  // installed in the full archive folder and userData stays shared, so
  // neither is a question this page asks.
  const simple = state.mode === "simple";
  const installs = (state.installs ?? []).filter(
    (install) => !simple || install.source === "steam",
  );
  const steamInstall = installs.find(
    (install) => install.source === "steam" && !install.windowsApps,
  );
  const storeInstall = installs.find(
    (install) => install.source === "msstore" || install.windowsApps,
  );
  const source =
    state.gameSource === "auto" ||
    state.gameSource === "steam_official" ||
    state.gameSource === "steam" ||
    state.gameSource === "msstore" ||
    state.gameSource === "steam_wine" ||
    state.gameSource === "steam_crossover"
      ? state.gameSource
      : "folder";
  const showFolder = simple || source === "steam" || source === "folder";
  const steamDetected = Boolean(steamInstall);
  const storeDetected = Boolean(storeInstall);
  const officialTitle =
    source === "auto"
      ? "Automatic installation."
      : source === "steam_official"
        ? "Steam (official) installation."
        : source === "msstore"
          ? "Microsoft Store installation."
          : source === "steam_wine"
            ? "Steam (Wine) installation."
            : "Steam (CrossOver) installation.";
  const officialReason =
    source === "auto"
      ? "The official launcher finds the game, so"
      : source === "steam_official"
        ? "The official Steam launcher finds the game, so"
        : source === "msstore"
          ? "WindowsApps is protected, so the official Xbox launcher is used and"
          : source === "steam_wine"
            ? "The official Steam launcher runs the game through Wine, so"
            : "The official Steam launcher runs the game through CrossOver, so";

  // The kit's picker updates the field itself; these two need the committed
  // state, so the picker does both and answers an empty path (which the field
  // reads as "nothing else to change").
  const pickGameDir = async (): Promise<string> => {
    setBrowseError(null);
    try {
      const path = await backend.BrowseFolder("Select the Steam game folder");
      if (path) {
        setGameDir(path);
        await commit(() => backend.SetGameDir(path));
      }
    } catch (failure) {
      setBrowseError(describeError(failure));
    }
    return "";
  };

  const pickEmuDir = async (): Promise<string> => {
    setBrowseError(null);
    try {
      const path = await backend.BrowseFolder("Select the emulator folder");
      if (path) {
        setEmuDir(path);
        await commit(() => backend.SetEmuDir(path));
      }
    } catch (failure) {
      setBrowseError(describeError(failure));
    }
    return "";
  };

  const chooseGame = (id: string) => {
    // Selecting a game only reads its folders: it must not flash the global
    // loading overlay over the page that already has everything it needs.
    void commit(() => backend.SelectGame(id));
  };

  const chooseInstall = (path: string) => {
    void commit(() => backend.SetGameInstall(path));
  };

  const saveIsolation = (isolate: boolean, auto = isolation.auto) => {
    void commit(() => backend.SetIsolation(isolate, auto, base));
  };

  return (
    <Stack gap="md" maw={920}>
      {browseError ? (
        <InfoBar severity="error">
          <Text size="sm">{browseError}</Text>
        </InfoBar>
      ) : null}

      <ConfigSection
        title="Game"
        description="Pick the game to configure. Its installation is chosen below."
        action={
          <Button
            variant="default"
            leftSection={<IconRefresh size={16} />}
            onClick={() => void run("Scanning for installations…", () => backend.DetectGames())}
          >
            Scan again
          </Button>
        }
      >
        <Group gap={8} wrap="wrap">
          {(state.games ?? []).map((game) => (
            <UnstyledButton
              key={game.id}
              className={`game-chip${state.gameId === game.id ? " selected" : ""}`}
              onClick={() => chooseGame(game.id)}
              aria-pressed={state.gameId === game.id}
            >
              <span className="game-chip-name">{game.name}</span>
              <Badge size="xs" variant="outline" color="gray">
                {game.code}
              </Badge>
            </UnstyledButton>
          ))}
        </Group>

        {state.gameId ? (
          <Text size="xs" c="dimmed" mt="sm">
            {selectedGame?.detected ? (
              <>
                Detected:{" "}
                <span className="path-preview" title={selectedGame.path}>
                  {selectedGame.path}
                </span>{" "}
                — wanted executable <strong>{state.gameExe}</strong>{" "}
                {state.gameSource === "msstore"
                  ? "(Microsoft Store)"
                  : `(Steam app ${selectedGame?.appId})`}
              </>
            ) : (
              <>
                Not detected on this PC — wanted executable <strong>{state.gameExe}</strong>.
              </>
            )}
          </Text>
        ) : null}
      </ConfigSection>

      {state.gameId ? (
        <ConfigSection
          title="Installation"
          description={
            simple
              ? "Choose a detected Steam installation, or the Steam folder by hand. Goldberg only works with Steam installations."
              : "Choose the installation source. Detected launchers are offered only when their installation exists; Automatic and Steam folder remain available when detection fails."
          }
        >
          {simple ? (
            <Stack gap={6}>
              {installs.map((install) => {
                const selected =
                  state.gameDir === install.path &&
                  (state.useEmu || state.gameSource === "msstore");
                return (
                  <RadioRow
                    key={install.path}
                    selected={selected}
                    title={install.windowsApps ? "Microsoft Store" : "Steam"}
                    badge={install.windowsApps ? "Official launcher" : "Goldberg emulator"}
                    description={install.path}
                    path
                    onClick={() => chooseInstall(install.path)}
                  />
                );
              })}
              {installs.length === 0 ? (
                <Text size="xs" c="dimmed">
                  No Steam installation was detected. Choose the Steam folder below.
                </Text>
              ) : null}
            </Stack>
          ) : (
            <Stack gap={6}>
              <RadioRow
                selected={source === "auto"}
                title="Automatic"
                badge="Official launcher"
                description="The official launcher finds the game itself; Goldberg is not used."
                onClick={() => chooseInstall("auto")}
              />
              {state.officialSteam && steamDetected ? (
                <RadioRow
                  selected={source === "steam_official"}
                  title="Steam (official)"
                  badge="Official launcher"
                  description="The official Steam launcher finds the game itself; Goldberg is not used."
                  onClick={() => chooseInstall("steam_official")}
                />
              ) : null}
              {steamDetected ? (
                <RadioRow
                  selected={source === "steam"}
                  title="Steam (Goldberg)"
                  badge="Goldberg emulator"
                  description={steamInstall?.path ?? ""}
                  path
                  onClick={() => chooseInstall("steam")}
                />
              ) : null}
              {hostWindows && storeDetected ? (
                <RadioRow
                  selected={source === "msstore"}
                  title="Microsoft Store"
                  badge="Official launcher"
                  description={storeInstall?.path ?? ""}
                  path
                  onClick={() => chooseInstall("msstore")}
                />
              ) : null}
              {!hostWindows && steamDetected ? (
                <>
                  <RadioRow
                    selected={source === "steam_wine"}
                    title="Steam (Wine)"
                    badge="Official launcher"
                    description="Runs the game through the official Steam launcher with Wine; Wine must be installed and Goldberg is not used."
                    onClick={() => chooseInstall("steam_wine")}
                  />
                  <RadioRow
                    selected={source === "steam_crossover"}
                    title="Steam (CrossOver)"
                    badge="Official launcher"
                    description="Runs the game through the official Steam launcher with CrossOver; CrossOver must be installed and Goldberg is not used."
                    onClick={() => chooseInstall("steam_crossover")}
                  />
                </>
              ) : null}
              <RadioRow
                selected={source === "folder"}
                title="Steam folder"
                badge="Goldberg emulator"
                description="Choose a Steam installation manually when detection missed it. Microsoft Store installations cannot use Goldberg."
                onClick={() => chooseInstall("folder")}
              />
            </Stack>
          )}

          {!state.useEmu ? (
            <InfoBar severity="warning">
              <Text size="sm">
                <strong>{officialTitle}</strong> {officialReason} the Goldberg emulator is not
                used: the account, DLCs and emulator downloads are skipped.
                {source === "auto" && installs.length === 0
                  ? " No installation was detected; the official launcher will try to find the game."
                  : ""}
                {state.gameId === "age4" ? " AoE IV's extra protections remain your responsibility." : ""}
              </Text>
            </InfoBar>
          ) : null}

          {showFolder ? (
            <Stack gap={4} mt="md">
              <Text size="sm" fw={600}>
                Steam folder
              </Text>
              <Text size="xs" c="dimmed">
                {simple
                  ? "Choose the Steam folder by hand when Steam did not have the game installed."
                  : source === "steam"
                    ? "The Steam folder Steam reported; change it if the game is installed elsewhere."
                    : "The Steam folder the Goldberg emulator will point at."}
              </Text>
              <div
                onBlur={(event) => {
                  if (!event.currentTarget.contains(event.relatedTarget as Node | null)) {
                    void commit(() => backend.SetGameDir(gameDir));
                  }
                }}
              >
                <PathPickerInput
                  value={gameDir}
                  onChange={setGameDir}
                  picker={pickGameDir}
                  ariaLabel="Steam folder"
                  placeholder="No Steam folder selected"
                />
              </div>
              {gameDir !== "" && !state.gameDirValid ? (
                <Text size="xs" c="red">
                  The executable is not there.
                </Text>
              ) : null}
              {!simple && gameDir === "" && !state.gameDirValid ? (
                <Text size="xs" c="red">
                  Choose the Steam folder to continue.
                </Text>
              ) : null}
            </Stack>
          ) : null}
        </ConfigSection>
      ) : null}

      {!simple ? (
      <ConfigSection title={state.useEmu ? "Emulator folder and userData" : "userData"}>
        <Stack gap="md">
          {state.useEmu ? (
            <Stack gap={4}>
              <Text size="sm" fw={600}>
                Emulator folder
              </Text>
              <Text size="xs" c="dimmed">
                Where the DLLs, the loader and the INI files go.
              </Text>
              <div
                onBlur={(event) => {
                  if (!event.currentTarget.contains(event.relatedTarget as Node | null)) {
                    void commit(() => backend.SetEmuDir(emuDir));
                  }
                }}
              >
                <PathPickerInput
                  value={emuDir}
                  onChange={setEmuDir}
                  picker={pickEmuDir}
                  ariaLabel="Emulator folder"
                  placeholder="No emulator folder selected"
                />
              </div>
            </Stack>
          ) : null}

          <Stack gap={6}>
            <Text size="sm" fw={600}>
              userData
            </Text>
            <Text size="xs" c="dimmed">
              Isolated profiles keep each account's data under one folder, so several accounts can
              share the machine without sharing a profile.
            </Text>
            <SegmentedControl
              value={isolation.isolate ? "isolated" : "shared"}
              onChange={(value) => saveIsolation(value === "isolated")}
              data={[
                { label: "Shared", value: "shared" },
                { label: "Isolated profiles", value: "isolated" },
              ]}
            />
            {isolation.isolate || !hostWindows ? (
              <>
                {isolation.isolate && hostWindows ? (
                  <WinUICheckbox
                    label={"Use the launcher's automatic base (%USERPROFILE%\\Games)"}
                    checked={isolation.auto}
                    onChange={(checked) => saveIsolation(true, checked)}
                  />
                ) : null}
                {!hostWindows || !isolation.auto ? (
                  <TextInput
                    label="Base folder"
                    description={
                      !isolation.isolate
                        ? "Only used when the profiles are isolated."
                        : isolation.needsBase
                          ? "The profile base cannot be derived from the game here: give the Wine prefix's drive_c."
                          : "Leave empty to let the launcher derive it."
                    }
                    placeholder={
                      hostWindows ? "%USERPROFILE%\\Documents" : "dosdevices/c:/users/steamuser"
                    }
                    value={base}
                    error={
                      isolation.needsBase && base === ""
                        ? "The profile needs a base folder."
                        : undefined
                    }
                    className="path-preview"
                    onChange={(event) => setBase(event.currentTarget.value)}
                    onBlur={() =>
                      void commit(() =>
                        backend.SetIsolation(isolation.isolate, isolation.auto, base),
                      )
                    }
                  />
                ) : null}
                {isolation.isolate && isolation.folder ? (
                  <Text size="xs" c="dimmed" className="path-preview">
                    {isolation.auto && hostWindows ? "Profile (derived): " : "Profile: "}
                    {isolation.folder}
                  </Text>
                ) : null}
              </>
            ) : null}
          </Stack>
        </Stack>

      </ConfigSection>
      ) : null}

      {state.mode !== "simple" && state.useEmu && optional.length > 0 ? (
        <ConfigSection title="Optional DLLs">
          <Text size="xs" c="dimmed" mb="xs">
            {state.launcher.certificateMode === "emulator"
              ? "The rest of the DLLs for this game are always copied."
              : "AgeFakeHostsCerts is skipped because the launcher handles certificates and hosts; only the DLLs the game still needs are copied."}
          </Text>
          <Stack gap="xs">
            {optional.map((dll) => (
              <WinUICheckbox
                key={dll.name}
                label={`${dll.name} — ${dll.note}`}
                checked={(state.optionalDlls ?? []).includes(dll.name)}
                onChange={(checked) => {
                  const current = state.optionalDlls ?? [];
                  const next = checked
                    ? [...current, dll.name]
                    : current.filter((name) => name !== dll.name);
                  void commit(() => backend.SetOptionalDLLs(next));
                }}
              />
            ))}
          </Stack>
        </ConfigSection>
      ) : null}
    </Stack>
  );
}
