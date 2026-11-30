import React from "react";
import { ActionIcon, Group, SegmentedControl, Select, Stack, Text, TextInput } from "@mantine/core";
import { IconFolderOpen } from "@tabler/icons-react";
import {
  ArgumentsField,
  CheckboxField,
  Field,
  PathField,
  SectionCard,
  SelectField,
  issueFor,
} from "../components/Fields";
import type { GameForm, ValidationError } from "../types";
import { clone, isMac, isWindows } from "../types";

export type GameSection = "commands" | "client" | "certificates" | "isolation";

interface Props {
  section: GameSection;
  form: GameForm;
  gameID: string;
  hasCertificateStore: boolean;
  issues: ValidationError[];
  sources: Record<string, string | undefined>;
  onChange: (form: GameForm) => void;
  onBrowseClient: () => void;
  onBrowseClientPath: () => void;
  onBrowseIsolationPath: () => void;
}

const OFFICIAL = "auto";

function officialOptions(gameID: string): string[] {
  if (isWindows()) return ["auto", "steam", "msstore"];
  if (isMac()) {
    return gameID === "age2"
      ? ["auto", "steam", "steam_crossover", "steam_wine"]
      : ["auto", "steam_crossover", "steam_wine"];
  }
  return ["auto", "steam", "steam_crossover", "steam_wine"];
}

export const GamePage: React.FC<Props> = ({
  section,
  form,
  gameID,
  hasCertificateStore,
  issues,
  sources,
  onChange,
  onBrowseClient,
  onBrowseClientPath,
  onBrowseIsolationPath,
}) => {
  const update = (patch: (draft: GameForm) => void) => {
    const draft = clone(form);
    patch(draft);
    onChange(draft);
  };
  const source = (key: string) => sources[key];
  const error = (field: string) => issueFor(issues, field, "error");
  const warning = (field: string) => issueFor(issues, field, "warning");
  const options = officialOptions(gameID);
  const knownOfficial = ["auto", "steam", "msstore", "steam_crossover", "steam_wine"];
  const isOfficial = knownOfficial.includes(form.client.executable);
  // A document copied from another platform may hold a keyword this one does
  // not offer. It stays visible so the error names the value being rejected.
  const selectOptions = options.includes(form.client.executable)
    ? options
    : [...options, form.client.executable];

  return (
    <Stack gap="md">
      <SectionCard
        hidden={section !== "commands"}
        title="Commands"
        description="Run around the launch; an empty list disables the command."
      >
        <ArgumentsField
          label="Setup command"
          description="Runs before anything is configured. It must exit with 0 for the launch to continue."
          source={source("Config.SetupCommand")}
          value={form.setupCommand}
          onChange={(value) => update((draft) => (draft.setupCommand = value))}
          error={error("Config.SetupCommand")}
          warning={warning("Config.SetupCommand")}
        />
        <ArgumentsField
          label="Revert command"
          description="Runs after the game exits and everything has been reverted, or earlier on an error."
          source={source("Config.RevertCommand")}
          value={form.revertCommand}
          onChange={(value) => update((draft) => (draft.revertCommand = value))}
          error={error("Config.RevertCommand")}
          warning={warning("Config.RevertCommand")}
        />
      </SectionCard>

      <SectionCard
        hidden={section !== "client"}
        title="Game client"
        description={
          hasCertificateStore
            ? "Which launcher starts the game and where it is installed."
            : "Which launcher starts the game."
        }
      >
        <Field
          label="Client executable"
          description="'auto' uses the official launcher available on this platform; a custom executable must be an absolute path."
          source={source("Client.Executable")}
          error={error("Client.Executable")}
          warning={warning("Client.Executable")}
          stack
          control={
            <Group gap={6} wrap="nowrap">
              <SegmentedControl
                data={[
                  { label: "Official", value: "official" },
                  { label: "Custom", value: "custom" },
                ]}
                value={isOfficial ? "official" : "custom"}
                onChange={(value) =>
                  update((draft) => (draft.client.executable = value === "official" ? OFFICIAL : ""))
                }
              />
              {isOfficial ? (
                <Select
                  data={selectOptions.map((option) => ({ value: option, label: option }))}
                  value={form.client.executable}
                  onChange={(value) => update((draft) => (draft.client.executable = value ?? OFFICIAL))}
                  allowDeselect={false}
                  style={{ flex: 1 }}
                />
              ) : (
                <>
                  <TextInput
                    value={form.client.executable}
                    onChange={(event) =>
                      update((draft) => (draft.client.executable = event.currentTarget.value))
                    }
                    placeholder="path to the game launcher"
                    style={{ flex: 1 }}
                  />
                  <ActionIcon variant="light" size="lg" onClick={onBrowseClient} aria-label="Browse client executable">
                    <IconFolderOpen size={16} />
                  </ActionIcon>
                </>
              )}
            </Group>
          }
        />
        <ArgumentsField
          label="Client arguments"
          description="Used with a custom launcher. {HostFilePath}, {CertFilePath}, {ApiCertFilePath} and {SigKeyFilePath} are replaced by the launcher."
          source={source("Client.ExecutableArgs")}
          value={form.client.executableArgs}
          onChange={(value) => update((draft) => (draft.client.executableArgs = value))}
          error={error("Client.ExecutableArgs")}
          warning={warning("Client.ExecutableArgs")}
        />
        {hasCertificateStore && (
          <PathField
            label="Game installation path"
            description="'auto' derives it from an official launcher. A custom launcher needs it because the game has a certificate store."
            source={source("Client.Path")}
            value={form.client.path}
            onChange={(value) => update((draft) => (draft.client.path = value))}
            onBrowse={onBrowseClientPath}
            error={error("Client.Path")}
            warning={warning("Client.Path")}
          />
        )}
      </SectionCard>

      <SectionCard
        hidden={section !== "certificates"}
        title="Certificates"
        description={
          hasCertificateStore
            ? "The server certificate this game trusts from its own store."
            : "This game has no certificate store, so there is nothing to trust in it."
        }
      >
        {hasCertificateStore ? (
          <CheckboxField
            label="Trust the server certificate in the game"
            description="Overrides the global setting for this game only; leave the global value as the default for the others."
            source={source("Config.Certificate.CanTrustInGame")}
            checked={form.certificate.canTrustInGame}
            onChange={(checked) => update((draft) => (draft.certificate.canTrustInGame = checked))}
            error={error("Config.Certificate.CanTrustInGame")}
            warning={warning("Config.Certificate.CanTrustInGame")}
          />
        ) : (
          <Field
            label="Trust the server certificate in the game"
            description="AoE I: DE and AoE IV: AE do not keep a game certificate store; the launcher never adds the server certificate to them."
            control={
              <Text size="sm" c="dimmed" fw={600}>
                Not applicable
              </Text>
            }
          />
        )}
      </SectionCard>

      <SectionCard
        hidden={section !== "isolation"}
        title="Isolation"
        description="Keeps profiles and metadata apart per launcher and game."
      >
        {gameID !== "age1" && (
          <SelectField
            label="Isolate metadata"
            description="'required' resolves to true with an official launcher and false otherwise."
            source={source("Client.Isolation.Metadata")}
            value={form.isolation.metadata}
            options={["required", "true", "false"]}
            onChange={(value) => update((draft) => (draft.isolation.metadata = value))}
            error={error("Client.Isolation.Metadata")}
            warning={warning("Client.Isolation.Metadata")}
          />
        )}
        {gameID === "age1" && (
          <Field
            label="Isolate metadata"
            description="Age of Empires: DE does not store metadata, so this setting is ignored."
            source={source("Client.Isolation.Metadata")}
            control={<Select data={[{ value: "required", label: "required" }]} value="required" disabled w={220} />}
          />
        )}
        <SelectField
          label="Isolate profiles"
          description="May conflict with cloud saves; disable cloud sync in the game launcher when enabling it."
          source={source("Client.Isolation.Profiles")}
          value={form.isolation.profiles}
          options={["required", "true", "false"]}
          onChange={(value) => update((draft) => (draft.isolation.profiles = value))}
          error={error("Client.Isolation.Profiles")}
          warning={warning("Client.Isolation.Profiles")}
        />
        <PathField
          label="Isolation path"
          description="Where isolated data is kept. On Linux and macOS a custom launcher with isolation needs a real path; 'auto' derives it from an official launcher."
          source={source("Client.Isolation.Path")}
          value={form.isolation.path}
          onChange={(value) => update((draft) => (draft.isolation.path = value))}
          onBrowse={onBrowseIsolationPath}
          error={error("Client.Isolation.Path")}
          warning={warning("Client.Isolation.Path")}
        />
      </SectionCard>
    </Stack>
  );
};
