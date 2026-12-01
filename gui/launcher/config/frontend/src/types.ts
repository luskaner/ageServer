import type { Document } from "../bindings/github.com/luskaner/ageServer/gui/launcher/config/models";
import type { ValidationError } from "../bindings/github.com/luskaner/ageServer/launcher-common/launcher/models";
import type { Info } from "../bindings/github.com/luskaner/ageServer/common/game/models";

export type { Document, Info, ValidationError };

// The generated forms keep TOML arrays nullable, because Go can marshal nil.
// The editor always works with lists, so these are the same shapes without the
// null that no control would know how to draw.
export interface MainConfigForm {
  canAddHost: boolean;
  canBroadcastBattleServer: string;
  log: boolean;
  canUseInternet: boolean;
}

export interface CertificateForm {
  canTrustInPc: string;
  canTrustInGame: boolean;
}

export interface MainServerForm {
  start: string;
  stop: string;
  singleAutoSelect: boolean;
  startWithoutConfirmation: boolean;
  executable: string;
  executableArgs: string[];
  games: string[];
  host: string;
  announcePorts: number[];
  announceMulticastGroups: string[];
}

export interface ApiForm {
  host: string;
}

export interface BattleServerManagerForm {
  run: string;
  executable: string;
  executableArgs: string[];
}

export interface MainForm {
  config: MainConfigForm;
  certificate: CertificateForm;
  server: MainServerForm;
  api: ApiForm;
  battleServerManager: BattleServerManagerForm;
}

export interface GameClientForm {
  executable: string;
  executableArgs: string[];
  path: string;
}

export interface IsolationForm {
  metadata: string;
  profiles: string;
  path: string;
}

export interface GameCertificateForm {
  canTrustInGame: boolean;
}

export interface GameForm {
  setupCommand: string[];
  revertCommand: string[];
  client: GameClientForm;
  isolation: IsolationForm;
  certificate: GameCertificateForm;
}

export function emptyMain(): MainForm {
  return {
    config: {
      canAddHost: true,
      canBroadcastBattleServer: "auto",
      log: false,
      canUseInternet: true,
    },
    certificate: {
      canTrustInPc: "local",
      canTrustInGame: true,
    },
    server: {
      start: "auto",
      stop: "auto",
      singleAutoSelect: false,
      startWithoutConfirmation: false,
      executable: "auto",
      executableArgs: [],
      games: [],
      host: "0.0.0.0",
      announcePorts: [31978],
      announceMulticastGroups: ["239.31.97.8"],
    },
    api: { host: "0.0.0.0" },
    battleServerManager: {
      run: "false",
      executable: "auto",
      executableArgs: [],
    },
  };
}

export function emptyGame(): GameForm {
  return {
    setupCommand: [],
    revertCommand: [],
    client: {
      executable: "auto",
      executableArgs: [],
      path: "auto",
    },
    isolation: {
      metadata: "required",
      profiles: "required",
      path: "auto",
    },
    certificate: {
      canTrustInGame: true,
    },
  };
}

export function normalizeMain(form: any | null | undefined): MainForm {
  const base = emptyMain();
  if (!form) return base;
  return {
    config: { ...base.config, ...form.config },
    certificate: { ...base.certificate, ...form.certificate },
    server: {
      ...base.server,
      ...form.server,
      executableArgs: form.server?.executableArgs ?? [],
      games: form.server?.games ?? [],
      announcePorts: form.server?.announcePorts ?? [],
      announceMulticastGroups: form.server?.announceMulticastGroups ?? [],
    },
    api: { ...base.api, ...form.api },
    battleServerManager: {
      ...base.battleServerManager,
      ...form.battleServerManager,
      executableArgs: form.battleServerManager?.executableArgs ?? [],
    },
  };
}

export function normalizeGame(form: any | null | undefined): GameForm {
  const base = emptyGame();
  if (!form) return base;
  return {
    setupCommand: form.setupCommand ?? [],
    revertCommand: form.revertCommand ?? [],
    client: {
      ...base.client,
      ...form.client,
      executableArgs: form.client?.executableArgs ?? [],
    },
    isolation: { ...base.isolation, ...form.isolation },
    certificate: { ...base.certificate, ...form.certificate },
  };
}

export function clone<T>(value: T): T {
  return JSON.parse(JSON.stringify(value)) as T;
}

export function isWindows(): boolean {
  return /Windows/.test(navigator.userAgent);
}

export function isMac(): boolean {
  return /Mac|iPhone|iPad/.test(navigator.userAgent);
}

export function gameName(games: Info[], id: string): string {
  return games.find((entry) => entry.id === id)?.name ?? id;
}
