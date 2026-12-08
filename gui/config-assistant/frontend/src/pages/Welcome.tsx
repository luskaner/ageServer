import { Badge, Group, SimpleGrid, Stack, Text, UnstyledButton } from "@mantine/core";
import type { State } from "../api";

type Mode = "simple" | "advanced";

type Props = {
  state: State;
  mode: Mode;
  onModeChange: (mode: Mode) => void;
};

const MODES: {
  id: Mode;
  title: string;
  description: string;
  badge?: string;
}[] = [
  {
    id: "simple",
    title: "Simple",
    badge: "Recommended",
    description:
      "Uses the Steam emulator (Goldberg) and fills in the recommended values; it only asks for the Steam installation.",
  },
  {
    id: "advanced",
    title: "Advanced",
    description: "You decide every step: folders, server, connection, account and DLCs.",
  },
];

export default function Welcome({ state, mode, onModeChange }: Props) {
  return (
    <Stack gap="md" maw={820}>
      <SimpleGrid cols={2} spacing="md">
        {MODES.map((entry) => {
          const selected = mode === entry.id;
          return (
            <UnstyledButton
              key={entry.id}
              className={`mode-card${selected ? " selected" : ""}`}
              onClick={() => onModeChange(entry.id)}
              aria-pressed={selected}
            >
              <Group gap="sm" wrap="nowrap" align="flex-start">
                <span className="mode-radio" aria-hidden="true" />
                <div style={{ flex: 1, minWidth: 0 }}>
                  <Group gap="sm" justify="space-between" wrap="nowrap">
                    <Text size="sm" fw={600}>
                      {entry.title}
                    </Text>
                    {entry.badge ? (
                      <Badge size="xs" radius="xl" variant="light" color="teal">
                        {entry.badge}
                      </Badge>
                    ) : null}
                  </Group>
                  <Text size="xs" c="dimmed" mt={6}>
                    {entry.description}
                  </Text>
                </div>
              </Group>
            </UnstyledButton>
          );
        })}
      </SimpleGrid>
    </Stack>
  );
}
