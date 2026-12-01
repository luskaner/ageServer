import React from "react";
import { ActionIcon, Button, Group, Stack, Text, TextInput } from "@mantine/core";
import {
  IconArrowDown,
  IconArrowUp,
  IconPlus,
  IconTerminal2,
  IconTrash,
} from "@tabler/icons-react";
import { SettingCard } from "@ageserver/ui";

interface Props {
  value: string[];
  onChange: (value: string[]) => void;
  error?: string;
  warning?: string;
  highlighted?: boolean;
}

/** The arguments appended to the executable, one field per entry. */
export const ArgList: React.FC<Props> = ({ value, onChange, error, warning, highlighted }) => {
  const replace = (index: number, next: string) => {
    const copy = [...value];
    copy[index] = next;
    onChange(copy);
  };

  const move = (index: number, offset: number) => {
    const target = index + offset;
    if (target < 0 || target >= value.length) return;
    const copy = [...value];
    [copy[index], copy[target]] = [copy[target], copy[index]];
    onChange(copy);
  };

  return (
    <SettingCard
      icon={<IconTerminal2 size={20} stroke={1.6} />}
      title="Extra arguments"
      description="Passed to the battle server after the arguments the manager owns. One argument per entry; quotes are kept as written."
      field="Executable.ExtraArgs"
      highlighted={highlighted}
      error={error}
      warning={warning}
    >
      <Stack gap={6}>
        {value.length === 0 && (
          <Text size="xs" c="dimmed">
            No extra arguments.
          </Text>
        )}
        {value.map((argument, index) => (
          <Group key={index} gap={6} wrap="nowrap">
            <TextInput
              value={argument}
              onChange={(event) => replace(index, event.currentTarget.value)}
              aria-label={`Extra argument ${index + 1}`}
              placeholder="-custom value"
              style={{ flex: 1, minWidth: 0 }}
            />
            <ActionIcon
              variant="subtle"
              aria-label="Move argument up"
              onClick={() => move(index, -1)}
              disabled={index === 0}
            >
              <IconArrowUp size={15} />
            </ActionIcon>
            <ActionIcon
              variant="subtle"
              aria-label="Move argument down"
              onClick={() => move(index, 1)}
              disabled={index === value.length - 1}
            >
              <IconArrowDown size={15} />
            </ActionIcon>
            <ActionIcon
              variant="subtle"
              color="red"
              aria-label="Remove argument"
              onClick={() => onChange(value.filter((_, current) => current !== index))}
            >
              <IconTrash size={15} />
            </ActionIcon>
          </Group>
        ))}
        <Button
          size="compact-sm"
          variant="default"
          leftSection={<IconPlus size={15} />}
          onClick={() => onChange([...value, ""])}
          w="fit-content"
        >
          Add argument
        </Button>
      </Stack>
    </SettingCard>
  );
};
