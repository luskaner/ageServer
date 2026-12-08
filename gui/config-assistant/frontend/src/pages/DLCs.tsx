import { useState } from "react";
import { Badge, Button, Group, SegmentedControl, Stack, Text } from "@mantine/core";
import { IconBrandSteam, IconRefresh } from "@tabler/icons-react";
import { CheckboxSettingCard, InfoBar, SettingCard, WinUICheckbox } from "@ageserver/ui";
import { backend, type State } from "../api";
import ConfigSection from "../components/ConfigSection";
import type { Commit, Run } from "../types";

type DlcEntry = NonNullable<State["dlcs"]>[number];

type DlcGroupCardProps = {
  title: string;
  entries: DlcEntry[];
  selected: string[];
  description?: string;
  readOnly?: boolean;
  unlockAll?: boolean;
  onChange?: (id: string, checked: boolean) => void;
};

/** A DLC group whose header opens the list, so a long catalogue stays compact. */
function DlcGroupCard({
  title,
  entries,
  selected,
  description,
  readOnly = false,
  unlockAll = false,
  onChange,
}: DlcGroupCardProps) {
  const [expanded, setExpanded] = useState(false);
  return (
    <SettingCard
      title={title}
      description={
        description ?? `${entries.length} DLC${entries.length === 1 ? "" : "s"}`
      }
      expanded={expanded}
      onToggle={() => setExpanded((open) => !open)}
      details={
        <Stack gap="xs">
          {entries.map((entry) => (
            <WinUICheckbox
              key={entry.id}
              label={`${entry.name} (${entry.id})`}
              checked={unlockAll || selected.includes(entry.id)}
              disabled={readOnly || unlockAll}
              onChange={(checked) => onChange?.(entry.id, checked)}
            />
          ))}
        </Stack>
      }
    />
  );
}

type Props = {
  state: State;
  run: Run;
  commit: Commit;
};

export default function DLCs({ state, run, commit }: Props) {
  if (!state.useEmu) {
    return (
      <Stack gap="md" maw={760}>
        <InfoBar severity="info">
          <Text size="sm">
            The official launcher is selected: DLCs are not configured because the Goldberg
            emulator is not used.
          </Text>
        </InfoBar>
      </Stack>
    );
  }

  if (!state.hasDlcs) {
    return (
      <Stack gap="md" maw={760}>
        <InfoBar severity="info">
          <Text size="sm">
            <strong>This game has no configs.app.ini.</strong> Age of Empires: Definitive Edition
            stores its content differently, so there are no DLC entries to unlock. The step is
            skipped.
          </Text>
        </InfoBar>
      </Stack>
    );
  }

  const dlc = state.dlc;
  const mode = dlc?.mode === "steam" ? "steam" : "manual";
  const selected = state.selectedDlcs ?? [];
  const allDlcs = state.dlcs ?? [];
  const groups = new Map<string, typeof allDlcs>();
  for (const entry of allDlcs) {
    const list = groups.get(entry.group) ?? [];
    list.push(entry);
    groups.set(entry.group, list);
  }

  const setSelected = (ids: string[], unlockAll = state.unlockAll) =>
    commit(() => backend.SetDLCs(ids, unlockAll));

  const signedIn = dlc?.signedIn ?? false;
  const owned = dlc?.owned ?? 0;
  const available = dlc?.available ?? allDlcs.length;

  return (
    <Stack gap="md" maw={900} className={mode === "steam" ? "dlc-readonly" : undefined}>
      <ConfigSection
        title="DLC selection"
        description={
          mode === "manual"
            ? "Choose the DLCs by hand. The emulator only reports what this list enables."
            : "Read the DLCs the signed-in Steam account owns."
        }
      >
        <Stack gap="sm">
          <Group justify="space-between" align="center" gap="md">
            <SegmentedControl
              value={mode}
              onChange={(value) => void commit(() => backend.SetDLCMode(value))}
              data={[
                { value: "manual", label: "Manually" },
                { value: "steam", label: "Use my Steam account" },
              ]}
              w={360}
            />
            {mode === "manual" ? (
              <Badge variant="light">
                {state.unlockAll ? "unlock_all" : `${selected.length} selected`}
              </Badge>
            ) : null}
          </Group>

          {mode === "manual" ? (
            <>
              <InfoBar severity="error">
                <Text size="sm">
                  <strong>Legal notice.</strong> Only follow this if you have a legal license in the
                  respective platform for the game and the configured DLCs.
                </Text>
              </InfoBar>

              <CheckboxSettingCard
                title="Unlock every DLC (unlock_all)"
                description="The emulator reports every DLC as owned."
                checked={state.unlockAll}
                onChange={(checked) => void commit(() => backend.SetDLCs(selected, checked))}
              />

              <Text size="xs" c="dimmed">
                Unselected entries stay commented out in configs.app.ini.
              </Text>
            </>
          ) : (
            <>
              {signedIn && !dlc?.fromSteam ? (
                <InfoBar severity="info">
                  <Text size="sm">
                    No DLC has been read yet. Use <strong>Refresh from Steam</strong>, or switch to{" "}
                    <strong>Manually</strong> to tick them yourself.
                  </Text>
                </InfoBar>
              ) : null}

              {dlc?.error ? (
                <InfoBar severity="error">
                  <Text size="sm">{dlc.error}</Text>
                </InfoBar>
              ) : null}

              {signedIn ? (
                <Stack gap="sm">
                  <Text size="sm">
                    Signed in as{" "}
                    <span className="path-preview">{dlc?.steamId || "your Steam account"}</span>
                  </Text>
                  <Text size="xs" c="dimmed">
                    The list is read from Steam's own store session. Every DLC is an app id, so the
                    DLCs in your account are marked as owned even when they are not installed on this
                    PC.
                  </Text>
                  <Group gap="sm">
                    <Button
                      leftSection={<IconRefresh size={16} />}
                      onClick={() =>
                        void run("Reading the DLCs your Steam account owns…", () =>
                          backend.SteamReadDLCs(),
                        )
                      }
                    >
                      Refresh from Steam
                    </Button>
                    <Button
                      variant="default"
                      onClick={() => void commit(() => backend.SteamSignOut())}
                    >
                      Sign out
                    </Button>
                  </Group>
                </Stack>
              ) : (
                <Stack gap="sm">
                  <Text size="sm">
                    Steam's own sign-in page opens in a separate window: your password never reaches
                    this assistant. Once the account is known, the assistant reads the DLCs the
                    account owns from Steam instead of marking the whole catalogue.
                  </Text>
                  <Group gap="sm">
                    <Button
                      leftSection={<IconBrandSteam size={18} />}
                      onClick={() =>
                        void run("Waiting for Steam sign-in…", () => backend.SteamSignIn())
                      }
                    >
                      Sign in with Steam
                    </Button>
                    <Text size="xs" c="dimmed">
                      A Steam window opens. Come back here when Steam answers.
                    </Text>
                  </Group>
                </Stack>
              )}
            </>
          )}
        </Stack>
      </ConfigSection>

      <ConfigSection
        title={mode === "manual" ? "DLC list" : "DLCs read from Steam"}
        description={
          mode === "manual"
            ? "Open a group to tick the content it contains."
            : "The account's owned DLCs, read-only while this mode is selected."
        }
      >
        <Stack gap="sm">
          {mode === "steam" ? (
            <>
              {dlc?.fromSteam ? (
                <Group gap="sm">
                  <Badge variant="light">
                    {owned} of {available} owned
                  </Badge>
                </Group>
              ) : null}
              <Text size="xs" c="dimmed">
                This list is read-only while the Steam account fills it. Switch to{" "}
                <strong>Manually</strong> to change an entry; the selection is kept.
              </Text>
            </>
          ) : null}

          {[...groups.entries()].map(([group, entries]) => (
            <DlcGroupCard
              key={group}
              title={group}
              entries={entries}
              selected={selected}
              unlockAll={mode === "manual" ? state.unlockAll : false}
              readOnly={mode === "steam"}
              onChange={
                mode === "manual"
                  ? (id, checked) => {
                      const next = checked
                        ? [...selected, id]
                        : selected.filter((selectedId) => selectedId !== id);
                      void setSelected(next);
                    }
                  : undefined
              }
            />
          ))}
        </Stack>
      </ConfigSection>
    </Stack>
  );
}
