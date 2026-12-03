import { useEffect, useState } from "react";
import {
  Badge,
  Button,
  Card,
  Group,
  SegmentedControl,
  Stack,
  Switch,
  Text,
  TextInput,
  UnstyledButton,
} from "@mantine/core";
import { IconAlertTriangle, IconRefresh, IconSearch } from "@tabler/icons-react";
import { InfoBar, PathPickerInput, SectionHeading, WinUICheckbox } from "@ageserver/ui";
import { backend, describeError, type State } from "../api";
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
  const targetWindows = state.targetOs === "windows";
  const optional = (state.dlls ?? []).filter((dll) => !dll.required);

  // The kit's picker updates the field itself; these two need the committed
  // state, so the picker does both and answers an empty path (which the field
  // reads as "nothing else to change").
  const pickGameDir = async (): Promise<string> => {
    setBrowseError(null);
    try {
      const path = await backend.BrowseFolder("Select the game folder");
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
    void run("Reading the game…", () => backend.SelectGame(id));
  };

  return (
    <Stack gap="md" maw={920}>
      <Group justify="flex-end" align="flex-start" wrap="nowrap" gap="md">
        <Button
          variant="subtle"
          leftSection={<IconRefresh size={16} />}
          onClick={() => void run("Scanning for installations…", () => backend.DetectGames())}
        >
          Scan again
        </Button>
      </Group>

      <Card withBorder className="app-card">
        <SectionHeading level="section" spaced>
          Installation
        </SectionHeading>
        <Stack gap={6} mt="xs">
          {(state.games ?? []).map((game) => (
            <UnstyledButton
              key={game.id}
              className={`row-button${state.gameId === game.id ? " selected-row" : ""}`}
              onClick={() => chooseGame(game.id)}
            >
              <Group gap={6} wrap="wrap">
                <Text size="sm" fw={state.gameId === game.id ? 700 : 500}>
                  {game.name}
                </Text>
                <Badge size="xs" variant="outline" color="gray">
                  {game.code}
                </Badge>
                {game.detected ? (
                  <Badge size="xs" color="teal" variant="light">
                    found
                  </Badge>
                ) : null}
                {game.windowsApps ? (
                  <Badge size="xs" color="gray" variant="light">
                    Microsoft Store
                  </Badge>
                ) : null}
              </Group>
              <Text size="xs" c="dimmed" className="path-preview">
                {game.detected ? game.path : game.exe}
              </Text>
            </UnstyledButton>
          ))}
        </Stack>
        {state.gameId ? (
          <Text size="xs" c="dimmed" mt="sm">
            Wanted executable: <strong>{state.gameExe}</strong> (Steam app{" "}
            {(state.games ?? []).find((game) => game.id === state.gameId)?.appId})
          </Text>
        ) : null}
      </Card>

      <Card withBorder className="app-card">
        <SectionHeading level="section" spaced>
          Folders
        </SectionHeading>
        <Stack gap="md" mt="xs">
          <Stack gap={4}>
            <Text size="sm" fw={600}>
              Game folder
            </Text>
            <Text size="xs" c="dimmed">
              The folder that holds the game's executable.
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
                ariaLabel="Game folder"
                placeholder="No game folder selected"
              />
            </div>
            {gameDir !== "" && !state.gameDirValid ? (
              <Text size="xs" c="red">
                The executable is not there.
              </Text>
            ) : null}
          </Stack>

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
        </Stack>
        {browseError ? (
          <Stack gap="sm" mt="sm">
            <InfoBar severity="error">
              <Group gap={6} wrap="nowrap" align="flex-start">
                <IconAlertTriangle size={16} style={{ flexShrink: 0, marginTop: 2 }} />
                <Text size="sm">{browseError}</Text>
              </Group>
            </InfoBar>
          </Stack>
        ) : null}
      </Card>

      <Card withBorder className="app-card">
        <SectionHeading level="section" spaced>
          userData
        </SectionHeading>
        <Text size="xs" c="dimmed" mb="sm">
          Isolated profiles keep each account's data under one folder, so several accounts can share
          the machine without sharing a profile.
        </Text>
        <Stack gap="sm">
          <SegmentedControl
            value={isolation.isolate ? "isolated" : "shared"}
            onChange={(value) =>
              void run("Saving the answer…", () =>
                backend.SetIsolation(value === "isolated", isolation.auto, isolation.base),
              )
            }
            data={[
              { label: "Shared userData", value: "shared" },
              { label: "Isolated profiles", value: "isolated" },
            ]}
          />
          {isolation.isolate || !targetWindows ? (
            <>
              {isolation.isolate && targetWindows ? (
                <Switch
                  label="Use the launcher's automatic base (%USERPROFILE%\\Games)"
                  checked={isolation.auto}
                  onChange={(event) =>
                    void run("Saving the answer…", () =>
                      backend.SetIsolation(true, event.currentTarget.checked, isolation.base),
                    )
                  }
                />
              ) : null}
              {!targetWindows || !isolation.auto ? (
                <TextInput
                  label="Base folder"
                  description={
                    !isolation.isolate
                      ? "Only used when the profiles are isolated."
                      : isolation.needsBase
                        ? "A Unix target cannot derive the profile base from the game: give the Wine prefix's drive_c."
                        : "Leave empty to let the launcher derive it."
                  }
                  placeholder={
                    targetWindows ? "%USERPROFILE%\\Documents" : "dosdevices/c:/users/steamuser"
                  }
                  value={base}
                  error={isolation.needsBase && base === "" ? "This target needs a base folder." : undefined}
                  className="path-preview"
                  onChange={(event) => setBase(event.currentTarget.value)}
                  onBlur={() =>
                    void commit(() => backend.SetIsolation(isolation.isolate, isolation.auto, base))
                  }
                />
              ) : null}
              {isolation.isolate && isolation.folder ? (
                <Text size="xs" c="dimmed" className="path-preview">
                  {isolation.auto && targetWindows ? "Profile (derived on the target): " : "Profile: "}
                  {isolation.folder}
                </Text>
              ) : null}
            </>
          ) : null}
        </Stack>
      </Card>

      {optional.length > 0 ? (
        <Card withBorder className="app-card">
          <SectionHeading level="section" spaced>
            Optional DLLs
          </SectionHeading>
          <Stack gap="xs" mt="xs">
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
          <Text size="xs" c="dimmed" mt="xs">
            The rest of the DLLs for this game are always copied.
          </Text>
        </Card>
      ) : null}

      {state.games?.some((game) => game.id === state.gameId && game.windowsApps) ? (
        <InfoBar severity="warning">
          <Group gap={6} wrap="nowrap" align="flex-start">
            <IconSearch size={16} style={{ flexShrink: 0, marginTop: 2 }} />
            <Text size="sm">
              <strong>Microsoft Store install.</strong> WindowsApps folders are protected: Windows
              may refuse to let the assistant read or write next to the executable. The
              configuration will still be written to the emulator folder.
            </Text>
          </Group>
        </InfoBar>
      ) : null}
    </Stack>
  );
}
