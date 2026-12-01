import type { Info } from "../bindings/github.com/luskaner/ageServer/common/game/models";
import type {
  GameDocument as BindingGameDocument,
  ValidationError,
} from "../bindings/github.com/luskaner/ageServer/gui/battle-server-manager/config/models";

export type { Info, ValidationError };
export type GameDocument = BindingGameDocument;

export interface Config {
  region: string;
  name: string;
  host: string;
  certsPath: string;
  executable: {
    path: string;
    extraArgs: string[];
  };
  ports: {
    bs: number;
    webSocket: number;
    outOfBand: number;
  };
}

export interface Document {
  path: string;
  game: string;
  suggestedName: string;
  new: boolean;
  content: string;
  config: Config;
  validationErrors: ValidationError[];
}

/** Anything the bindings can return; normalizeDocument fills the null gaps. */
type RawDocument = Partial<Omit<Document, "config" | "validationErrors">> & {
  config?: Partial<Config> & {
    executable?: { path?: string; extraArgs?: string[] | null };
    ports?: { bs?: number; webSocket?: number; outOfBand?: number };
  };
  validationErrors?: ValidationError[] | null;
};

export function normalizeConfig(config: RawDocument["config"]): Config {
  return {
    region: config?.region ?? "auto",
    name: config?.name ?? "auto",
    host: config?.host ?? "auto",
    certsPath: config?.certsPath ?? "auto",
    executable: {
      path: config?.executable?.path ?? "auto",
      extraArgs: config?.executable?.extraArgs ?? [],
    },
    ports: {
      bs: config?.ports?.bs ?? 0,
      webSocket: config?.ports?.webSocket ?? 0,
      outOfBand: config?.ports?.outOfBand ?? 0,
    },
  };
}

export function normalizeDocument(document: RawDocument | null): Document | null {
  if (!document) return null;
  return {
    path: document.path ?? "",
    game: document.game ?? "",
    suggestedName: document.suggestedName ?? "",
    new: document.new ?? false,
    content: document.content ?? "",
    config: normalizeConfig(document.config),
    validationErrors: document.validationErrors ?? [],
  };
}

export function clone<T>(value: T): T {
  return JSON.parse(JSON.stringify(value)) as T;
}

export function baseName(path: string): string {
  return path.split(/[\\/]/).pop() || path;
}

export function gameFromPath(path: string): string | null {
  const match = /^config\.([^.]+)\.toml$/i.exec(baseName(path));
  return match?.[1]?.toLowerCase() ?? null;
}
