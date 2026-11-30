import React from "react";
import {
  ActionIcon,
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

export interface FieldProps {
  label: string;
  description?: string;
  source?: string;
  /** The configuration key this row edits, when an error can point at it. */
  field?: string;
  error?: string;
  warning?: string;
  control?: React.ReactNode;
  stack?: boolean;
  children?: React.ReactNode;
}

/** The field a launcher error asked the editor to show, or null. */
export const HighlightedFieldContext = React.createContext<string | null>(null)

/** One setting row: title, control and the messages for the field. */
export const Field: React.FC<FieldProps> = ({
  label,
  description,
  field,
  error,
  warning,
  control,
  stack = false,
  children,
}) => {
  const highlightedField = React.useContext(HighlightedFieldContext)
  const highlighted = field !== undefined && highlightedField === field
  const ref = React.useRef<HTMLDivElement>(null)

  // The section is painted before this effect runs, so the row can scroll itself
  // into view once the launcher has selected the section that holds it.
  React.useEffect(() => {
    if (!highlighted) return
    const frame = window.requestAnimationFrame(() =>
      ref.current?.scrollIntoView({ block: "center", behavior: "smooth" }),
    )
    return () => window.cancelAnimationFrame(frame)
  }, [highlighted])

  return (
    <Card
      ref={ref}
      withBorder
      radius="md"
      p="md"
      data-config-field={field}
      className={
        highlighted
          ? "app-card config-field-card config-field-card--highlight"
          : "app-card config-field-card"
      }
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
          <Text size="sm" fw={600}>
            {label}
          </Text>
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
  )
}

export const SectionCard: React.FC<{
  title?: string;
  description?: string;
  hidden?: boolean;
  children: React.ReactNode;
}> = ({ title, description, hidden = false, children }) => (
  <Stack gap="sm" style={hidden ? { display: "none" } : undefined}>
    {title && (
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
    )}
    <Stack gap="sm">{children}</Stack>
  </Stack>
);

export const CheckboxField: React.FC<{
  label: string;
  description?: string;
  source?: string;
  field?: string;
  checked: boolean;
  onChange: (checked: boolean) => void;
  error?: string;
  warning?: string;
}> = ({ label, description, source, field, checked, onChange, error, warning }) => (
  <Field
    label={label}
    description={description}
    source={source}
    field={field}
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
  field?: string;
  value: string;
  options: string[];
  onChange: (value: string) => void;
  error?: string;
  warning?: string;
}> = ({ label, description, source, field, value, options, onChange, error, warning }) => (
  <Field
    label={label}
    description={description}
    source={source}
    field={field}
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
  field?: string;
  value: string;
  placeholder?: string;
  onChange: (value: string) => void;
  error?: string;
  warning?: string;
}> = ({ label, description, source, field, value, placeholder, onChange, error, warning }) => (
  <Field
    label={label}
    description={description}
    source={source}
    field={field}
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
  field?: string;
  value: string;
  onBrowse: () => void;
  onChange: (value: string) => void;
  error?: string;
  warning?: string;
}> = ({ label, description, source, field, value, onBrowse, onChange, error, warning }) => (
  <Field
    label={label}
    description={description}
    source={source}
    field={field}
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
  field?: string;
  value: string[];
  onChange: (value: string[]) => void;
  error?: string;
  warning?: string;
}> = ({ label, description, source, field, value, onChange, error, warning }) => (
  <Field
    label={label}
    description={description}
    source={source}
    field={field}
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
  field?: string;
  value: string[];
  onChange: (value: string[]) => void;
  placeholder?: string;
  error?: string;
  warning?: string;
}> = ({ label, description, source, field, value, onChange, placeholder, error, warning }) => (
  <Field
    label={label}
    description={description}
    source={source}
    field={field}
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
  field?: string;
  value: number[];
  onChange: (value: number[]) => void;
  error?: string;
  warning?: string;
}> = ({ label, description, source, field, value, onChange, error, warning }) => (
  <Field
    label={label}
    description={description}
    source={source}
    field={field}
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
