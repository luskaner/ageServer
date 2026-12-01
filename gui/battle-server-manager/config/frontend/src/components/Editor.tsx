import React from "react";
import { NumberInput, Stack, Text, TextInput } from "@mantine/core";
import {
  IconCertificate,
  IconId,
  IconNetwork,
  IconPlugConnected,
  IconServer,
  IconTerminal2,
} from "@tabler/icons-react";
import { AutoManualCard, PathPickerInput, SettingCard } from "@ageserver/ui";
import { ArgList } from "./ArgList";
import { SECTION_LABELS, SectionKey } from "../labels";
import type { Config, ValidationError } from "../types";

interface Props {
  section: SectionKey;
  gameID: string;
  config: Config;
  issues: ValidationError[];
  highlight: string | null;
  onChange: (config: Config) => void;
  onBrowseExecutable: () => Promise<string>;
  onBrowseCertificates: () => Promise<string>;
}

function issueFor(issues: ValidationError[], field: string, severity: "error" | "warning") {
  return issues.find((issue) => issue.field === field && issue.severity === severity)?.message;
}

const CA_EXPECTED: Record<string, string[]> = {
  age4: ["cert.pem", "key.pem"],
  athens: ["cert.pem", "key.pem"],
};

/** The five cards of a game document, one page at a time like the other editors. */
export const Editor: React.FC<Props> = ({
  section,
  gameID,
  config,
  issues,
  highlight,
  onChange,
  onBrowseExecutable,
  onBrowseCertificates,
}) => {
  const update = (patch: Partial<Config>) => onChange({ ...config, ...patch });
  const error = (field: string) => issueFor(issues, field, "error");
  const warning = (field: string) => issueFor(issues, field, "warning");
  const highlighted = (field: string) => highlight === field;
  const certificateNames = CA_EXPECTED[gameID] ?? ["selfsigned_cert.pem", "selfsigned_key.pem"];

  if (section === "identity") {
    return (
      <Stack gap="sm" aria-label={SECTION_LABELS.identity}>
        <AutoManualCard
          key="region"
          icon={<IconId size={20} stroke={1.6} />}
          title="Region"
          description="Internal identifier used by games that do not show a name. It must be unique among running servers."
          field="Region"
          highlighted={highlighted("Region")}
          error={error("Region")}
          warning={warning("Region")}
          value={config.region}
          onChange={(value) => update({ region: value })}
          automaticContent={
            <Text size="xs" c="dimmed">
              Uses the generated name.
            </Text>
          }
        >
          {({ value, onChange: setValue }) => (
            <TextInput value={value} onChange={(event) => setValue(event.currentTarget.value)} w={360} />
          )}
        </AutoManualCard>
        <AutoManualCard
          key="name"
          icon={<IconServer size={20} stroke={1.6} />}
          title="Name"
          description="Display name in games that support it. It must be unique among running servers."
          field="Name"
          highlighted={highlighted("Name")}
          error={error("Name")}
          warning={warning("Name")}
          value={config.name}
          onChange={(value) => update({ name: value })}
          automaticContent={
            <Text size="xs" c="dimmed">
              Picks the first free name: Server, Server (1), Server (2)…
            </Text>
          }
        >
          {({ value, onChange: setValue }) => (
            <TextInput value={value} onChange={(event) => setValue(event.currentTarget.value)} w={360} />
          )}
        </AutoManualCard>
      </Stack>
    );
  }

  if (section === "network") {
    return (
      <Stack gap="sm">
        <AutoManualCard
          key="host"
          icon={<IconNetwork size={20} stroke={1.6} />}
          title="Host"
          description="Hostname or IPv4 address the server advertises. A hostname resolves to its first non-loopback address."
          field="Host"
          highlighted={highlighted("Host")}
          error={error("Host")}
          warning={warning("Host")}
          value={config.host}
          onChange={(value) => update({ host: value })}
          automaticContent={
            <Text size="xs" c="dimmed">
              Uses the address clients use to reach this server.
            </Text>
          }
        >
          {({ value, onChange: setValue }) => (
            <TextInput
              value={value}
              onChange={(event) => setValue(event.currentTarget.value)}
              placeholder="server.local or 192.168.1.10"
              w={360}
            />
          )}
        </AutoManualCard>
      </Stack>
    );
  }

  if (section === "certificates") {
    return (
      <Stack gap="sm">
        <AutoManualCard
          key="certsPath"
          icon={<IconCertificate size={20} stroke={1.6} />}
          title="Certificates folder"
          description={`The folder that holds ${certificateNames.join(" and ")}.`}
          field="CertsPath"
          highlighted={highlighted("CertsPath")}
          error={error("CertsPath")}
          warning={warning("CertsPath")}
          value={config.certsPath}
          onChange={(value) => update({ certsPath: value })}
          automaticContent={
            <Text size="xs" c="dimmed">
              Tries ./server/resources/certificates, ../server/resources/certificates and
              ../../server/resources/certificates.
            </Text>
          }
        >
          {({ value, onChange: setValue }) => (
            <PathPickerInput
              value={value}
              onChange={setValue}
              picker={onBrowseCertificates}
              ariaLabel="Certificates folder"
              placeholder="Folder with the server certificates"
              browseLabel="Browse…"
            />
          )}
        </AutoManualCard>
        <Text size="xs" c="dimmed">
          These files are used by the manager, not copied or created by this editor.
        </Text>
      </Stack>
    );
  }

  if (section === "executable") {
    return (
      <Stack gap="sm">
        <AutoManualCard
          key="executablePath"
          icon={<IconTerminal2 size={20} stroke={1.6} />}
          title="Battle server executable"
          description="Automatic searches Steam on every platform and Xbox on Windows; Linux and macOS also look inside Steam Wine/CrossOver prefixes. AoM and AoE IV use the AoE II: DE battle server."
          field="Executable.Path"
          highlighted={highlighted("Executable.Path")}
          error={error("Executable.Path")}
          warning={warning("Executable.Path")}
          value={config.executable.path}
          onChange={(value) =>
            update({ executable: { ...config.executable, path: value } })
          }
          automaticContent={
            <Text size="xs" c="dimmed">
              Steam, Xbox on Windows, and Steam Wine/CrossOver on Linux and macOS.
            </Text>
          }
        >
          {({ value, onChange: setValue }) => (
            <PathPickerInput
              value={value}
              onChange={setValue}
              picker={onBrowseExecutable}
              ariaLabel="Battle server executable"
              placeholder="Path to the battle server executable"
              browseLabel="Browse…"
            />
          )}
        </AutoManualCard>
        <ArgList
          value={config.executable.extraArgs}
          onChange={(extraArgs) =>
            update({ executable: { ...config.executable, extraArgs } })
          }
          error={error("Executable.ExtraArgs")}
          warning={warning("Executable.ExtraArgs")}
          highlighted={highlighted("Executable.ExtraArgs")}
        />
      </Stack>
    );
  }

  const port = (field: string, title: string, value: number, setValue: (next: number) => void, description: string, disabled = false) => (
    <SettingCard
      icon={<IconPlugConnected size={20} stroke={1.6} />}
      title={title}
      description={description}
      field={field}
      highlighted={highlighted(field)}
      error={error(field)}
      warning={warning(field)}
      disabled={disabled}
      control={
        <NumberInput
          value={value}
          onChange={(next) => setValue(typeof next === "number" ? next : 0)}
          min={0}
          max={65535}
          allowDecimal={false}
          clampBehavior="strict"
          aria-label={title}
          w={160}
          disabled={disabled}
        />
      }
    />
  );

  return (
    <Stack gap="sm">
      {port(
        "Ports.Bs",
        "Battle server port",
        config.ports.bs,
        (bs) => update({ ports: { ...config.ports, bs } }),
        "Main battle server port. Zero lets the manager pick a free port.",
      )}
      {port(
        "Ports.WebSocket",
        "WebSocket port",
        config.ports.webSocket,
        (webSocket) => update({ ports: { ...config.ports, webSocket } }),
        "Additional WebSocket port. Zero lets the manager pick a free port.",
      )}
      {port(
        "Ports.OutOfBand",
        "Out-of-band port",
        config.ports.outOfBand,
        (outOfBand) => update({ ports: { ...config.ports, outOfBand } }),
        gameID === "age1"
          ? "Ignored for Age of Empires: DE."
          : "Observer port. Zero lets the manager pick a free port.",
        gameID === "age1",
      )}
    </Stack>
  );
};
