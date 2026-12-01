import React from "react";
import {
  ActionIcon,
  Box,
  Button,
  Group,
  NumberInput,
  Stack,
  Text,
  TextInput,
} from "@mantine/core";
import {
  IconApi,
  IconArrowBackUp,
  IconArrowDown,
  IconArrowUp,
  IconBroadcast,
  IconClock,
  IconDatabase,
  IconDeviceGamepad2,
  IconFolder,
  IconLogs,
  IconId,
  IconNetwork,
  IconPlayerPlay,
  IconPlayerStop,
  IconPlus,
  IconSettings,
  IconShield,
  IconShieldCheck,
  IconSpeakerphone,
  IconTerminal2,
  IconTrash,
  IconWorld,
} from "@tabler/icons-react";
import {
  AutoManualCard,
  ChoiceSelect,
  PathPickerInput,
  SettingCard,
  WinUICheckbox,
} from "@ageserver/ui";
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

// The icon column is part of the row, not decoration: it is what makes every
// launcher setting read like the server configurator's and keeps the messages
// under a row aligned with its title.
const FIELD_ICONS: Record<string, React.ReactNode> = {
  "Config.CanAddHost": <IconNetwork size={20} stroke={1.6} />,
  "Config.Log": <IconLogs size={20} stroke={1.6} />,
  "Config.CanUseInternet": <IconWorld size={20} stroke={1.6} />,
  "Config.Certificate.CanTrustInPc": <IconShieldCheck size={20} stroke={1.6} />,
  "Config.Certificate.CanTrustInGame": <IconShield size={20} stroke={1.6} />,
  "Config.CanBroadcastBattleServer": <IconBroadcast size={20} stroke={1.6} />,
  "Server.Start": <IconPlayerPlay size={20} stroke={1.6} />,
  "Server.Stop": <IconPlayerStop size={20} stroke={1.6} />,
  "Server.Host": <IconNetwork size={20} stroke={1.6} />,
  "Server.Games": <IconDeviceGamepad2 size={20} stroke={1.6} />,
  "Server.SingleAutoSelect": <IconSettings size={20} stroke={1.6} />,
  "Server.StartWithoutConfirmation": <IconPlayerPlay size={20} stroke={1.6} />,
  "Server.AnnouncePorts": <IconSpeakerphone size={20} stroke={1.6} />,
  "Server.AnnounceMulticastGroups": <IconBroadcast size={20} stroke={1.6} />,
  "Server.Executable": <IconTerminal2 size={20} stroke={1.6} />,
  "Server.ExecutableArgs": <IconTerminal2 size={20} stroke={1.6} />,
  "Server.Api.Host": <IconApi size={20} stroke={1.6} />,
  "Server.BattleServerManager.Run": <IconClock size={20} stroke={1.6} />,
  "Server.BattleServerManager.Executable": <IconTerminal2 size={20} stroke={1.6} />,
  "Server.BattleServerManager.ExecutableArgs": <IconTerminal2 size={20} stroke={1.6} />,
  "Config.SetupCommand": <IconTerminal2 size={20} stroke={1.6} />,
  "Config.RevertCommand": <IconArrowBackUp size={20} stroke={1.6} />,
  "Client.Executable": <IconTerminal2 size={20} stroke={1.6} />,
  "Client.ExecutableArgs": <IconTerminal2 size={20} stroke={1.6} />,
  "Client.Path": <IconFolder size={20} stroke={1.6} />,
  "Client.Isolation.Metadata": <IconDatabase size={20} stroke={1.6} />,
  "Client.Isolation.Profiles": <IconId size={20} stroke={1.6} />,
  "Client.Isolation.Path": <IconFolder size={20} stroke={1.6} />,
}

/** The icon of a setting, by the key the editor and Go share. */
export function fieldIcon(field?: string): React.ReactNode {
  return (field && FIELD_ICONS[field]) || <IconSettings size={20} stroke={1.6} />
}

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
  return (
    <SettingCard
      icon={fieldIcon(field)}
      title={label}
      description={description}
      field={field}
      highlighted={field !== undefined && highlightedField === field}
      error={error}
      warning={warning}
      control={stack ? undefined : control}
      children={stack ? control : children}
    />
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
      <WinUICheckbox
        checked={checked}
        onChange={onChange}
        label={checked ? "Enabled" : "Disabled"}
        ariaLabel={label}
      />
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
      <ChoiceSelect
        value={value}
        options={options}
        onChange={onChange}
        ariaLabel={label}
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

/**
 * A path whose automatic value is `auto`: the switch turns Custom on and the
 * collapsible under the row holds the value and its native picker. The path is
 * kept editable because it may contain environment variables.
 */
export const PathField: React.FC<{
  label: string;
  description?: string;
  source?: string;
  field?: string;
  value: string;
  onBrowse: () => Promise<string>;
  onChange: (value: string) => void;
  placeholder?: string;
  error?: string;
  warning?: string;
}> = ({
  label,
  description,
  source,
  field,
  value,
  onBrowse,
  onChange,
  placeholder,
  error,
  warning,
}) => {
  const highlightedField = React.useContext(HighlightedFieldContext);
  return (
    <AutoManualCard
      icon={fieldIcon(field)}
      title={label}
      description={description}
      field={field}
      highlighted={field !== undefined && highlightedField === field}
      error={error}
      warning={warning}
      value={value}
      onChange={onChange}
      switchOn="custom"
      labels={["Custom", "Automatic"]}
    >
      {(manual) => (
        <PathPickerInput
          {...manual}
          picker={onBrowse}
          ariaLabel={`Browse ${label}`}
          placeholder={placeholder ?? "path"}
          failureTitle={`${label} not selected`}
        />
      )}
    </AutoManualCard>
  );
};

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
          variant="default"
          w="fit-content"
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
      variant="default"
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
