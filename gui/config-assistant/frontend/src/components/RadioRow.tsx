import { Badge, Group, Text, UnstyledButton } from "@mantine/core";

type Props = {
  selected: boolean;
  title: string;
  description?: string;
  badge?: string;
  path?: boolean;
  onClick: () => void;
};

/** One answer of a single-choice list: the mockups' radio row. */
export function RadioRow({ selected, title, description, badge, path, onClick }: Props) {
  return (
    <UnstyledButton
      className={`radio-row${selected ? " selected" : ""}`}
      onClick={onClick}
      aria-pressed={selected}
    >
      <span className="radio-dot" aria-hidden="true" />
      <span className="radio-row-body">
        <Group gap={6} wrap="wrap">
          <Text size="sm" fw={selected ? 600 : 500}>
            {title}
          </Text>
          {badge ? (
            <Badge size="xs" variant="light" color="gray">
              {badge}
            </Badge>
          ) : null}
        </Group>
        {description ? (
          <Text
            size="xs"
            c="dimmed"
            mt={2}
            className={path ? "radio-row-path" : undefined}
            title={path ? description : undefined}
          >
            {description}
          </Text>
        ) : null}
      </span>
    </UnstyledButton>
  );
}
