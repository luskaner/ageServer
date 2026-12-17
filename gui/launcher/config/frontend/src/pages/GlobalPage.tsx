import React from "react";
import { MultiSelect, Stack } from "@mantine/core";
import { SectionHeading } from "@ageserver/ui";
import {
  ArgumentsField,
  CheckboxField,
  Field,
  PathField,
  PortsField,
  SelectField,
  SectionCard,
  StringsField,
  TextField,
  issueFor,
} from "../components/Fields";
import type { Info, MainForm, ValidationError } from "../types";
import { clone, isWindows } from "../types";

export type GlobalSection = "general" | "server" | "announcement" | "programs" | "manager";

interface Props {
  section: GlobalSection;
  form: MainForm;
  games: Info[];
  issues: ValidationError[];
  sources: Record<string, string | undefined>;
  onChange: (form: MainForm) => void;
  onBrowseServer: () => Promise<string>;
  onBrowseManager: () => Promise<string>;
}

export const GlobalPage: React.FC<Props> = ({
  form,
  games,
  issues,
  sources,
  section,
  onChange,
  onBrowseServer,
  onBrowseManager,
}) => {
  const update = (patch: (draft: MainForm) => void) => {
    const draft = clone(form);
    patch(draft);
    onChange(draft);
  };
  const source = (key: string) => sources[key];
  const error = (field: string) => issueFor(issues, field, "error");
  const warning = (field: string) => issueFor(issues, field, "warning");
  const trustOptions = ["auto", "false", "local"];
  if (!navigator.userAgent.includes("Linux")) trustOptions.splice(2, 0, "user");

  return (
    <Stack gap="md">
      <SectionCard hidden={section !== "general"}>
        <CheckboxField
          label="Add a local DNS entry"
          description="Needed to connect with the official domain; requires administrator rights."
          source={source("Config.CanAddHost")}
          field="Config.CanAddHost"
          checked={form.config.canAddHost}
          onChange={(checked) => update((draft) => (draft.config.canAddHost = checked))}
          error={error("Config.CanAddHost")}
          warning={warning("Config.CanAddHost")}
        />
        <CheckboxField
          label="Log more information"
          description="Writes a launcher log next to the configuration; enable it when reporting an error."
          source={source("Config.Log")}
          field="Config.Log"
          checked={form.config.log}
          onChange={(checked) => update((draft) => (draft.config.log = checked))}
          error={error("Config.Log")}
          warning={warning("Config.Log")}
        />
        <CheckboxField
          label="Allow internet lookups"
          description="Looks up official domains; the launcher still works with the statically known ones."
          source={source("Config.CanUseInternet")}
          field="Config.CanUseInternet"
          checked={form.config.canUseInternet}
          onChange={(checked) => update((draft) => (draft.config.canUseInternet = checked))}
          error={error("Config.CanUseInternet")}
          warning={warning("Config.CanUseInternet")}
        />
        <SelectField
          label="Trust the server certificate on this PC"
          description="Automatic resolves to 'user' on macOS and 'local' elsewhere; 'user' is unavailable on Linux."
          source={source("Config.Certificate.CanTrustInPc")}
          field="Config.Certificate.CanTrustInPc"
          value={form.certificate.canTrustInPc}
          options={trustOptions}
          onChange={(value) => update((draft) => (draft.certificate.canTrustInPc = value))}
          error={error("Config.Certificate.CanTrustInPc")}
          warning={warning("Config.Certificate.CanTrustInPc")}
        />
        <CheckboxField
          label="Trust the certificate in the game"
          description="Default for games with their own certificate store; each game document can override it. AoE I: DE, AoE IV: AE, and DoW: DE have no game certificate store."
          source={source("Config.Certificate.CanTrustInGame")}
          field="Config.Certificate.CanTrustInGame"
          checked={form.certificate.canTrustInGame}
          onChange={(checked) => update((draft) => (draft.certificate.canTrustInGame = checked))}
          error={error("Config.Certificate.CanTrustInGame")}
          warning={warning("Config.Certificate.CanTrustInGame")}
        />
      </SectionCard>

      <SectionCard hidden={section !== "server"}>
        <SelectField
          label="Start the server"
          description="Automatic starts a server only when none is found."
          source={source("Server.Start")}
          field="Server.Start"
          value={form.server.start}
          options={["auto", "true", "false"]}
          onChange={(value) => update((draft) => (draft.server.start = value))}
          error={error("Server.Start")}
          warning={warning("Server.Start")}
        />
        <SelectField
          label="Stop the server"
          description="Automatic stops the server only when this launcher started it."
          source={source("Server.Stop")}
          field="Server.Stop"
          value={form.server.stop}
          options={["auto", "true", "false"]}
          onChange={(value) => update((draft) => (draft.server.stop = value))}
          error={error("Server.Stop")}
          warning={warning("Server.Stop")}
        />
        <TextField
          label="Server host"
          description="Used only when Start is No. '0.0.0.0' means every local interface; a hostname or IPv4 address names a remote server."
          source={source("Server.Host")}
          field="Server.Host"
          value={form.server.host}
          onChange={(value) => update((draft) => (draft.server.host = value))}
          error={error("Server.Host")}
          warning={warning("Server.Host")}
        />
        <Field
          label="Games to serve"
          description="Empty serves only the game being launched. If set, it must include that game; the list is shared by every game."
          source={source("Server.Games")}
          field="Server.Games"
          error={error("Server.Games")}
          warning={warning("Server.Games")}
          stack
          control={
            <MultiSelect
              data={games.map((entry) => ({ value: entry.id, label: entry.code }))}
              value={form.server.games}
              onChange={(value) => update((draft) => (draft.server.games = value))}
              placeholder="The launched game"
              clearable
              searchable
            />
          }
        />
        <CheckboxField
          label="Auto-select a single discovered server"
          description="Not recommended when players connect with the official game launcher."
          source={source("Server.SingleAutoSelect")}
          field="Server.SingleAutoSelect"
          checked={form.server.singleAutoSelect}
          onChange={(checked) => update((draft) => (draft.server.singleAutoSelect = checked))}
          error={error("Server.SingleAutoSelect")}
          warning={warning("Server.SingleAutoSelect")}
        />
        <CheckboxField
          label="Start without confirmation"
          description="Starts a server without asking when Start is Automatic and none was found."
          source={source("Server.StartWithoutConfirmation")}
          field="Server.StartWithoutConfirmation"
          checked={form.server.startWithoutConfirmation}
          onChange={(checked) => update((draft) => (draft.server.startWithoutConfirmation = checked))}
          error={error("Server.StartWithoutConfirmation")}
          warning={warning("Server.StartWithoutConfirmation")}
        />
      </SectionCard>

      <SectionCard hidden={section !== "announcement"}>
        <SectionHeading level="group">Send</SectionHeading>
        <SelectField
          label="Broadcast the battle server"
          description={
            isWindows()
              ? "Announces this PC's battle server on every LAN interface instead of the preferred one; Automatic lets the launcher decide. Only meaningful for games other than AoM, AoE IV, and DoW: DE."
              : "Only meaningful on Windows; on this platform the run always behaves as No."
          }
          source={source("Config.CanBroadcastBattleServer")}
          field="Config.CanBroadcastBattleServer"
          value={form.config.canBroadcastBattleServer}
          options={["auto", "false"]}
          onChange={(value) => update((draft) => (draft.config.canBroadcastBattleServer = value))}
          error={error("Config.CanBroadcastBattleServer")}
          warning={warning("Config.CanBroadcastBattleServer")}
        />
        <SectionHeading level="group" spaced>
          Listen
        </SectionHeading>
        <PortsField
          label="Announce ports"
          description="Ports the launcher listens on to find servers. Without 31978, default-configured servers will not be discovered."
          source={source("Server.AnnouncePorts")}
          field="Server.AnnouncePorts"
          value={form.server.announcePorts}
          onChange={(value) => update((draft) => (draft.server.announcePorts = value))}
          error={error("Server.AnnouncePorts")}
          warning={warning("Server.AnnouncePorts")}
        />
        <StringsField
          label="Multicast groups"
          description="IPv4 multicast groups the launcher joins. Without 239.31.97.8, default servers will not be discovered via multicast."
          source={source("Server.AnnounceMulticastGroups")}
          field="Server.AnnounceMulticastGroups"
          value={form.server.announceMulticastGroups}
          onChange={(value) => update((draft) => (draft.server.announceMulticastGroups = value))}
          placeholder="239.31.97.8"
          error={error("Server.AnnounceMulticastGroups")}
          warning={warning("Server.AnnounceMulticastGroups")}
        />
      </SectionCard>

      <SectionCard hidden={section !== "programs"}>
        <PathField
          label="Server executable"
          description="Automatic looks for the server next to the launcher; a custom path may use environment variables."
          source={source("Server.Executable")}
          field="Server.Executable"
          value={form.server.executable}
          onChange={(value) => update((draft) => (draft.server.executable = value))}
          onBrowse={onBrowseServer}
          placeholder="path to the server executable"
          error={error("Server.Executable")}
          warning={warning("Server.Executable")}
        />
        <ArgumentsField
          label="Server arguments"
          description="Must contain exactly one -e followed by {Game}; {Games} is not supported."
          source={source("Server.ExecutableArgs")}
          field="Server.ExecutableArgs"
          value={form.server.executableArgs}
          onChange={(value) => update((draft) => (draft.server.executableArgs = value))}
          error={error("Server.ExecutableArgs")}
          warning={warning("Server.ExecutableArgs")}
        />
        <TextField
          label="API host"
          description="'0.0.0.0' uses the API embedded in the server; any other hostname or IPv4 address uses a standalone API on port 443."
          source={source("Server.Api.Host")}
          field="Server.Api.Host"
          value={form.api.host}
          onChange={(value) => update((draft) => (draft.api.host = value))}
          error={error("Server.Api.Host")}
          warning={warning("Server.Api.Host")}
        />
      </SectionCard>

      <SectionCard hidden={section !== "manager"}>
        <SelectField
          label="When to run the manager"
          description="As required starts it only for combinations that need it; No disables it."
          source={source("Server.BattleServerManager.Run")}
          field="Server.BattleServerManager.Run"
          value={form.battleServerManager.run}
          options={["required", "true", "false"]}
          onChange={(value) => update((draft) => (draft.battleServerManager.run = value))}
          error={error("Server.BattleServerManager.Run")}
          warning={warning("Server.BattleServerManager.Run")}
        />
        <PathField
          label="Manager executable"
          description="Automatic looks for battle-server-manager next to the launcher; a custom path may use environment variables."
          source={source("Server.BattleServerManager.Executable")}
          field="Server.BattleServerManager.Executable"
          value={form.battleServerManager.executable}
          onChange={(value) => update((draft) => (draft.battleServerManager.executable = value))}
          onBrowse={onBrowseManager}
          placeholder="path to the manager executable"
          error={error("Server.BattleServerManager.Executable")}
          warning={warning("Server.BattleServerManager.Executable")}
        />
        <ArgumentsField
          label="Manager arguments"
          description="{Game} is replaced by the game identifier."
          source={source("Server.BattleServerManager.ExecutableArgs")}
          field="Server.BattleServerManager.ExecutableArgs"
          value={form.battleServerManager.executableArgs}
          onChange={(value) => update((draft) => (draft.battleServerManager.executableArgs = value))}
          error={error("Server.BattleServerManager.ExecutableArgs")}
          warning={warning("Server.BattleServerManager.ExecutableArgs")}
        />
      </SectionCard>
    </Stack>
  );
};
