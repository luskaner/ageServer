import React from "react";
import { Select, Stack } from "@mantine/core";
import { AutoManualCard, choiceOptions, PathPickerInput } from "@ageserver/ui";
import {
  ArgumentsField,
  CheckboxField,
  HighlightedFieldContext,
  PathField,
  SectionCard,
  SelectField,
  fieldIcon,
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
  onBrowseClient: () => Promise<string>;
  onBrowseClientPath: () => Promise<string>;
  onBrowseIsolationPath: () => Promise<string>;
}

const OFFICIAL = "auto";

function officialOptions(gameID: string): string[] {
  if (isWindows()) {
    return gameID === "dow1-de" ? ["auto", "steam"] : ["auto", "steam", "msstore"];
  }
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
  const highlightedField = React.useContext(HighlightedFieldContext);
  const options = officialOptions(gameID);
  const knownOfficial = ["auto", "steam", "msstore", "steam_crossover", "steam_wine"];
  // A document copied from another platform may hold a keyword this one does
  // not offer. It stays visible so the error names the value being rejected.
  const selectOptions = options.includes(form.client.executable)
    ? options
    : [...options, form.client.executable];

  return (
    <Stack gap="md">
      <SectionCard hidden={section !== "commands"}>
        <ArgumentsField
          label="Setup command"
          description="Runs before anything is configured. It must exit with 0 for the launch to continue."
          source={source("Config.SetupCommand")}
          field="Config.SetupCommand"
          value={form.setupCommand}
          onChange={(value) => update((draft) => (draft.setupCommand = value))}
          error={error("Config.SetupCommand")}
          warning={warning("Config.SetupCommand")}
        />
        <ArgumentsField
          label="Revert command"
          description="Runs after the game exits and everything has been reverted, or earlier on an error."
          source={source("Config.RevertCommand")}
          field="Config.RevertCommand"
          value={form.revertCommand}
          onChange={(value) => update((draft) => (draft.revertCommand = value))}
          error={error("Config.RevertCommand")}
          warning={warning("Config.RevertCommand")}
        />
      </SectionCard>

      <SectionCard hidden={section !== "client"}>
        <AutoManualCard
          icon={fieldIcon("Client.Executable")}
          title="Client executable"
          description="Official uses the launcher available on this platform; Custom is a launcher of your own, with an absolute path."
          field="Client.Executable"
          highlighted={highlightedField === "Client.Executable"}
          error={error("Client.Executable")}
          warning={warning("Client.Executable")}
          value={form.client.executable}
          onChange={(value) => update((draft) => (draft.client.executable = value))}
          isAutomatic={(value) => knownOfficial.includes(value)}
          automaticValue={OFFICIAL}
          switchOn="custom"
          labels={["Custom", "Official"]}
          automaticContent={
            <Select
              data={choiceOptions(selectOptions)}
              value={form.client.executable}
              onChange={(value) => update((draft) => (draft.client.executable = value ?? OFFICIAL))}
              allowDeselect={false}
              aria-label="Official launcher"
            />
          }
        >
          {(manual) => (
            <PathPickerInput
              {...manual}
              picker={onBrowseClient}
              ariaLabel="Browse client executable"
              placeholder="path to the game launcher"
              failureTitle="Client executable not selected"
            />
          )}
        </AutoManualCard>
        <ArgumentsField
          label="Client arguments"
          description="Used with a custom launcher. {HostFilePath}, {CertFilePath}, {ApiCertFilePath} and {SigKeyFilePath} are replaced by the launcher."
          source={source("Client.ExecutableArgs")}
          field="Client.ExecutableArgs"
          value={form.client.executableArgs}
          onChange={(value) => update((draft) => (draft.client.executableArgs = value))}
          error={error("Client.ExecutableArgs")}
          warning={warning("Client.ExecutableArgs")}
        />
        {hasCertificateStore && (
          <PathField
            label="Game installation path"
            description="Automatic derives it from an official launcher. A custom launcher needs it because the game has a certificate store."
            source={source("Client.Path")}
            field="Client.Path"
            value={form.client.path}
            onChange={(value) => update((draft) => (draft.client.path = value))}
            onBrowse={onBrowseClientPath}
            error={error("Client.Path")}
            warning={warning("Client.Path")}
          />
        )}
      </SectionCard>

      {hasCertificateStore && (
        <SectionCard hidden={section !== "certificates"}>
          <CheckboxField
            label="Trust the server certificate in the game"
            description="Overrides the global setting for this game only; leave the global value as the default for the others."
            source={source("Config.Certificate.CanTrustInGame")}
            field="Config.Certificate.CanTrustInGame"
            checked={form.certificate.canTrustInGame}
            onChange={(checked) => update((draft) => (draft.certificate.canTrustInGame = checked))}
            error={error("Config.Certificate.CanTrustInGame")}
            warning={warning("Config.Certificate.CanTrustInGame")}
          />
        </SectionCard>
      )}

      <SectionCard hidden={section !== "isolation"}>
        {gameID !== "age1" && gameID !== "dow1-de" && (
          <SelectField
            label="Isolate metadata"
            description="As required resolves to yes with an official launcher and no otherwise."
            source={source("Client.Isolation.Metadata")}
            field="Client.Isolation.Metadata"
            value={form.isolation.metadata}
            options={["required", "true", "false"]}
            onChange={(value) => update((draft) => (draft.isolation.metadata = value))}
            error={error("Client.Isolation.Metadata")}
            warning={warning("Client.Isolation.Metadata")}
          />
        )}
        <SelectField
          label="Isolate profiles"
          description="May conflict with cloud saves; disable cloud sync in the game launcher when enabling it."
          source={source("Client.Isolation.Profiles")}
          field="Client.Isolation.Profiles"
          value={form.isolation.profiles}
          options={["required", "true", "false"]}
          onChange={(value) => update((draft) => (draft.isolation.profiles = value))}
          error={error("Client.Isolation.Profiles")}
          warning={warning("Client.Isolation.Profiles")}
        />
        <PathField
          label="Isolation path"
          description="Where isolated data is kept. On Linux and macOS a custom launcher with isolation needs a real path; Automatic derives it from an official launcher."
          source={source("Client.Isolation.Path")}
          field="Client.Isolation.Path"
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
