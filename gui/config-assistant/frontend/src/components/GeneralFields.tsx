import { Textarea, TextInput } from "@mantine/core";
import { SettingCard } from "@ageserver/ui";

/**
 * The launcher's general configuration as the two steps edit it.
 *
 * The shape is the library's flat `launchercfg.General`, because the wizard
 * shows the effective values: which document a key lives in is the writer's
 * business, not a person's. Go marshals a nil slice as null, so every list is
 * normalized before a row joins or maps it.
 */
export type General = {
  path: string;
  gamePath: string;
  exists: boolean;
  gameExists: boolean;
  issues: { field: string; message: string; severity: string }[];
  canAddHost: boolean;
  canUseInternet: boolean;
  log: boolean;
  canTrustInPc: string;
  canTrustInGame: boolean;
  canBroadcastBattleServer: string;
  setupCommand: string[];
  revertCommand: string[];
  start: string;
  stop: string;
  host: string;
  games: string[];
  singleAutoSelect: boolean;
  startWithoutConfirmation: boolean;
  announcePorts: number[];
  announceMulticastGroups: string[];
  serverExecutable: string;
  serverArgs: string[];
  apiHost: string;
  managerRun: string;
  managerExecutable: string;
  managerArgs: string[];
  clientExecutable: string;
  clientArgs: string[];
  clientPath: string;
  isolationMetadata: string;
  isolationProfiles: string;
  isolationPath: string;
  clientOptions: string[];
  hasCertificateStore: boolean;
  battleServerRequired: boolean;
  hasMetadata: boolean;
};

/** A General with every list empty and the launcher's own defaults. */
export function normalizeGeneral(raw: unknown): General {
  const base: General = {
    path: "",
    gamePath: "",
    exists: false,
    gameExists: false,
    issues: [],
    canAddHost: true,
    canUseInternet: true,
    log: false,
    canTrustInPc: "local",
    canTrustInGame: true,
    canBroadcastBattleServer: "auto",
    setupCommand: [],
    revertCommand: [],
    start: "auto",
    stop: "auto",
    host: "",
    games: [],
    singleAutoSelect: false,
    startWithoutConfirmation: false,
    announcePorts: [],
    announceMulticastGroups: [],
    serverExecutable: "auto",
    serverArgs: [],
    apiHost: "0.0.0.0",
    managerRun: "false",
    managerExecutable: "auto",
    managerArgs: [],
    clientExecutable: "auto",
    clientArgs: [],
    clientPath: "auto",
    isolationMetadata: "required",
    isolationProfiles: "required",
    isolationPath: "auto",
    clientOptions: ["auto"],
    hasCertificateStore: false,
    battleServerRequired: false,
    hasMetadata: true,
  };
  const value = (raw ?? {}) as Partial<General>;
  return {
    ...base,
    ...value,
    issues: value.issues ?? [],
    setupCommand: value.setupCommand ?? [],
    revertCommand: value.revertCommand ?? [],
    games: value.games ?? [],
    announcePorts: value.announcePorts ?? [],
    announceMulticastGroups: value.announceMulticastGroups ?? [],
    serverArgs: value.serverArgs ?? [],
    managerArgs: value.managerArgs ?? [],
    clientArgs: value.clientArgs ?? [],
    clientOptions: value.clientOptions ?? base.clientOptions,
  };
}

/**
 * One row of the launcher's general configuration. Every row here is a row of
 * the same setting card the rest of the wizard paints, because the two steps
 * that edit the launcher's documents belong to this window and not to a second
 * form beside it.
 */
export const TextRow: React.FC<{
  title: string;
  description?: string;
  field: string;
  value: string;
  onChange: (value: string) => void;
  placeholder?: string;
}> = ({ title, description, field, value, onChange, placeholder }) => (
  <SettingCard
    title={title}
    description={description}
    field={field}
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

/** A row whose value is a list of lines: arguments, ports or groups. */
export const LinesRow: React.FC<{
  title: string;
  description?: string;
  field: string;
  value: string[];
  onChange: (value: string[]) => void;
  placeholder?: string;
}> = ({ title, description, field, value, onChange, placeholder }) => (
  <SettingCard title={title} description={description} field={field}>
    <Textarea
      value={value.join("\n")}
      placeholder={placeholder}
      autosize
      minRows={2}
      maxRows={8}
      onChange={(event) =>
        onChange(
          event.currentTarget.value
            .split("\n")
            .map((line) => line.trim())
            .filter((line) => line !== ""),
        )
      }
    />
  </SettingCard>
);
