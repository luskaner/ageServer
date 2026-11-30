import React from "react";
import {
  ActionIcon,
  Badge,
  Box,
  Button,
  Card,
  Group,
  NumberInput,
  SegmentedControl,
  Select,
  Stack,
  Text,
  TextInput,
} from "@mantine/core";
import {
  IconArrowDown,
  IconArrowUp,
  IconFolderOpen,
  IconPlus,
  IconTrash,
} from "@tabler/icons-react";
import { WinUICheckbox } from "@ageserver/ui";
import type { ValidationError } from "../types";

function sourceColour(source?: string): string {
  if (source === "game") return "teal";
  if (source === "global") return "blue";
  return "gray";
}

export const SourceBadge: React.FC<{ source?: string }> = ({ source }) => {
  if (!source) return null;
  return (
    <Badge size="xs" variant="light" color={sourceColour(source)} tt="lowercase">
      {source}
    </Badge>
  );
};

export interface FieldProps {
  label: string;
  description?: string;
  source?: string;
  error?: string;
  warning?: string;
  control?: React.ReactNode;
  stack?: boolean;
  children?: React.ReactNode;
}

/** One setting row: title, source, control and the messages for the field. */
export const Field: React.FC<FieldProps> = ({
  label,
  description,
  source,
  error,
  warning,
  control,
  stack = false,
  children,
}) => (
  <Card
    withBorder
    radius="md"
    p="md"
    className="app-card config-field-card"
    style={{ borderColor: error ? "var(--mantine-color-error)" : "var(--app-card-border)" }}
  >
    <Group
      className="config-field-row"
      justify="space-between"
      align={stack ? "stretch" : "center"}
      wrap={stack ? "wrap" : "nowrap"}
      gap="md"
    >
      <Box className="config-field-label" style={{ flex: 1, minWidth: 220 }}>
        <Group gap={6} wrap="nowrap">
          <Text size="sm" fw={600}>
            {label}
          </Text>
          <SourceBadge source={source} />
        </Group>
        {description && (
          <Text size="xs" c="dimmed" mt={2}>
            {description}
          </Text>
        )}
      </Box>
      <Box
        className="config-field-control"
        style={
          stack
            ? { width: "100%" }
            : { flexShrink: 0, minWidth: 220, display: "flex", justifyContent: "flex-end" }
        }
      >
        {control}
      </Box>
    </Group>
    {children}
    {error && (
      <Text size="xs" c="red" mt={6}>
        {error}
      </Text>
    )}
    {warning && (
      <Text size="xs" mt={6} style={{ color: "var(--mantine-color-warning)" }}>
        {warning}
      </Text>
    )}
  </Card>
);

export const SectionCard: React.FC<{
  title: string;
  description?: string;
  children: React.ReactNode;
}> = ({ title, description, children }) => (
  <Stack gap="sm">
    <Box>
      <Text size="sm" fw={600}>
        {title}
      </Text>
      {description && (
        <Text size="xs" c="dimmed" mt={2}>
          {description}
        </Text>
      )}
    </Box>
    <Stack gap="sm">{children}</Stack>
  </Stack>
);

export const CheckboxField: React.FC<{
  label: string;
  description?: string;
  source?: string;
  checked: boolean;
  onChange: (checked: boolean) => void;
  error?: string;
  warning?: string;
}> = ({ label, description, source, checked, onChange, error, warning }) => (
  <Field
    label={label}
    description={description}
    source={source}
    error={error}
    warning={warning}
    control={
      <Box w="100%" style={{ display: "flex", justifyContent: "flex-end" }}>
        <WinUICheckbox
          checked={checked}
          onChange={onChange}
          label={checked ? "Enabled" : "Disabled"}
          ariaLabel={label}
        />
      </Box>
    }
  />
);

export const SelectField: React.FC<{
  label: string;
  description?: string;
  source?: string;
  value: string;
  options: string[];
  onChange: (value: string) => void;
  error?: string;
  warning?: string;
}> = ({ label, description, source, value, options, onChange, error, warning }) => (
  <Field
    label={label}
    description={description}
    source={source}
    error={error}
    warning={warning}
    control={
      <Select
        // Keep a value copied from another platform visible instead of
        // silently showing an empty select: the Go error names what is wrong.
        data={(value && !options.includes(value) ? [...options, value] : options).map((option) => ({
          value: option,
          label: option,
        }))}
        value={value}
        onChange={(next) => onChange(next ?? "")}
        allowDeselect={false}
        w={220}
      />
    }
  />
);

export const TextField: React.FC<{
  label: string;
  description?: string;
  source?: string;
  value: string;
  placeholder?: string;
  onChange: (value: string) => void;
  error?: string;
  warning?: string;
}> = ({ label, description, source, value, placeholder, onChange, error, warning }) => (
  <Field
    label={label}
    description={description}
    source={source}
    error={error}
    warning={warning}
    control={
      <TextInput
        value={value}
        placeholder={placeholder}
        onChange={(event) => onChange(event.currentTarget.value)}
        w={260}
      />
    }
  />
);

export const PathField: React.FC<{
  label: string;
  description?: string;
  source?: string;
  value: string;
  onBrowse: () => void;
  onChange: (value: string) => void;
  error?: string;
  warning?: string;
}> = ({ label, description, source, value, onBrowse, onChange, error, warning }) => (
  <Field
    label={label}
    description={description}
    source={source}
    error={error}
    warning={warning}
    control={
      <Group gap={6} wrap="nowrap" className="config-path-row">
        <SegmentedControl
          data={[
            { label: "Automatic", value: "auto" },
            { label: "Custom", value: "custom" },
          ]}
          value={value === "auto" ? "auto" : "custom"}
          onChange={(next) => onChange(next === "auto" ? "auto" : "")}
        />
        {value !== "auto" && (
          <>
            <TextInput
              value={value}
              onChange={(event) => onChange(event.currentTarget.value)}
              w={230}
              placeholder="path"
            />
            <ActionIcon variant="light" size="lg" onClick={onBrowse} aria-label={`Browse ${label}`}>
              <IconFolderOpen size={16} />
            </ActionIcon>
          </>
        )}
      </Group>
    }
  />
);

export const ArgumentsField: React.FC<{
  label: string;
  description?: string;
  source?: string;
  value: string[];
  onChange: (value: string[]) => void;
  error?: string;
  warning?: string;
}> = ({ label, description, source, value, onChange, error, warning }) => (
  <Field
    label={label}
    description={description}
    source={source}
    error={error}
    warning={warning}
    stack
    control={<StringRows value={value} onChange={onChange} placeholder="argument" />}
  />
);

export const StringsField: React.FC<{
  label: string;
  description?: string;
  source?: string;
  value: string[];
  onChange: (value: string[]) => void;
  placeholder?: string;
  error?: string;
  warning?: string;
}> = ({ label, description, source, value, onChange, placeholder, error, warning }) => (
  <Field
    label={label}
    description={description}
    source={source}
    error={error}
    warning={warning}
    stack
    control={<StringRows value={value} onChange={onChange} placeholder={placeholder ?? "value"} />}
  />
);

export const PortsField: React.FC<{
  label: string;
  description?: string;
  source?: string;
  value: number[];
  onChange: (value: number[]) => void;
  error?: string;
  warning?: string;
}> = ({ label, description, source, value, onChange, error, warning }) => (
  <Field
    label={label}
    description={description}
    source={source}
    error={error}
    warning={warning}
    stack
    control={
      <Stack gap={6}>
        {value.map((port, index) => (
          <Group key={`${index}-${port}`} gap={6} wrap="nowrap">
            <NumberInput
              value={port}
              min={1}
              max={65535}
              onChange={(next) => {
                const parsed = typeof next === "number" ? next : Number(next);
                const updated = [...value];
                updated[index] = Number.isFinite(parsed) ? parsed : 0;
                onChange(updated);
              }}
              w={160}
            />
            <ActionIcon
              variant="subtle"
              color="red"
              onClick={() => onChange(value.filter((_, current) => current !== index))}
              aria-label="Remove port"
            >
              <IconTrash size={16} />
            </ActionIcon>
          </Group>
        ))}
        <Button
          size="compact-sm"
          variant="light"
          leftSection={<IconPlus size={14} />}
          onClick={() => onChange([...value, 31978])}
        >
          Add port
        </Button>
      </Stack>
    }
  />
);

const StringRows: React.FC<{
  value: string[];
  onChange: (value: string[]) => void;
  placeholder: string;
}> = ({ value, onChange, placeholder }) => (
  <Stack gap={6}>
    {value.map((item, index) => (
      <Group key={index} gap={6} wrap="nowrap">
        <TextInput
          value={item}
          placeholder={placeholder}
          onChange={(event) => {
            const updated = [...value];
            updated[index] = event.currentTarget.value;
            onChange(updated);
          }}
          style={{ flex: 1 }}
        />
        <ActionIcon
          variant="subtle"
          disabled={index === 0}
          onClick={() => onChange(move(value, index, -1))}
          aria-label="Move up"
        >
          <IconArrowUp size={16} />
        </ActionIcon>
        <ActionIcon
          variant="subtle"
          disabled={index === value.length - 1}
          onClick={() => onChange(move(value, index, 1))}
          aria-label="Move down"
        >
          <IconArrowDown size={16} />
        </ActionIcon>
        <ActionIcon
          variant="subtle"
          color="red"
          onClick={() => onChange(value.filter((_, current) => current !== index))}
          aria-label="Remove"
        >
          <IconTrash size={16} />
        </ActionIcon>
      </Group>
    ))}
    <Button
      size="compact-sm"
      variant="light"
      leftSection={<IconPlus size={14} />}
      onClick={() => onChange([...value, ""])}
      w="fit-content"
    >
      Add entry
    </Button>
  </Stack>
);

function move<T>(items: T[], from: number, delta: number): T[] {
  const to = from + delta;
  if (to < 0 || to >= items.length) return items;
  const copy = [...items];
  [copy[from], copy[to]] = [copy[to], copy[from]];
  return copy;
}

export function issueFor(issues: ValidationError[], field: string, severity: "error" | "warning"): string | undefined {
  return issues.find((issue) => issue.field === field && issue.severity === severity)?.message;
}
