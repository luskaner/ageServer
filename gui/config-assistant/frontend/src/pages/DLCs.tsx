import { Badge, Button, Card, Group, Stack, Text } from "@mantine/core";
import { IconAlertTriangle, IconCheck, IconX } from "@tabler/icons-react";
import { InfoBar, SectionHeading, SwitchSettingCard, WinUICheckbox } from "@ageserver/ui";
import { backend, type State } from "../api";
import type { Commit } from "../types";

type Props = {
  state: State;
  commit: Commit;
};

export default function DLCs({ state, commit }: Props) {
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

  const selected = state.selectedDlcs ?? [];
  const allDlcs = state.dlcs ?? [];
  const groups = new Map<string, typeof allDlcs>();
  for (const dlc of allDlcs) {
    const list = groups.get(dlc.group) ?? [];
    list.push(dlc);
    groups.set(dlc.group, list);
  }

  const setSelected = (ids: string[], unlockAll = state.unlockAll) =>
    commit(() => backend.SetDLCs(ids, unlockAll));

  return (
    <Stack gap="md" maw={900}>
      <InfoBar severity="error">
        <Group gap={6} wrap="nowrap" align="flex-start">
          <IconAlertTriangle size={16} style={{ flexShrink: 0, marginTop: 2 }} />
          <Text size="sm">
            <strong>Legal notice.</strong> ONLY FOLLOW THIS IF YOU HAVE A LEGAL LICENSE IN THE
            RESPECTIVE PLATFORM FOR THE GAME AND THE CONFIGURED DLCS.
          </Text>
        </Group>
      </InfoBar>

      <SwitchSettingCard
        title="Unlock every DLC (unlock_all)"
        description="The README's shortcut: the emulator reports every DLC as owned."
        checked={state.unlockAll}
        onChange={(checked) => void commit(() => backend.SetDLCs(selected, checked))}
      />

      <Card withBorder className="app-card">
        <Group gap="sm">
          <Badge variant="light">{state.unlockAll ? "unlock_all" : `${selected.length} selected`}</Badge>
          <Button
            variant="subtle"
            size="compact-sm"
            leftSection={<IconCheck size={14} />}
            onClick={() => void setSelected(allDlcs.map((dlc) => dlc.id))}
          >
            All
          </Button>
          <Button
            variant="subtle"
            size="compact-sm"
            leftSection={<IconX size={14} />}
            onClick={() => void setSelected([])}
          >
            None
          </Button>
        </Group>
      </Card>

      {[...groups.entries()].map(([group, dlcs]) => (
        <Card withBorder className="app-card" key={group}>
          <SectionHeading level="section" spaced>
            {group}
          </SectionHeading>
          <Stack gap="xs" mt="xs">
            {dlcs.map((dlc) => (
              <WinUICheckbox
                key={dlc.id}
                label={`${dlc.name} (${dlc.id})`}
                checked={state.unlockAll || selected.includes(dlc.id)}
                disabled={state.unlockAll}
                onChange={(checked) => {
                  const next = checked
                    ? [...selected, dlc.id]
                    : selected.filter((id) => id !== dlc.id);
                  void setSelected(next);
                }}
              />
            ))}
          </Stack>
        </Card>
      ))}

      <Text size="xs" c="dimmed">
        Unselected entries stay commented out in configs.app.ini, which is what the README's block
        shows.
      </Text>
    </Stack>
  );
}
