import { Events } from "@wailsio/runtime";
import * as Bindings from "../bindings/github.com/luskaner/ageServer/gui/config-assistant";
import type {
  DefenderInfo,
  State,
} from "../bindings/github.com/luskaner/ageServer/config-assistant/assistant/models";

export const backend = Bindings.Service;

export type { DefenderInfo, State };

export type Step = NonNullable<State["steps"]>[number];

/** describeError is the sentence a page shows for a rejected call. */
export function describeError(error: unknown): string {
  if (error instanceof Error && error.message) {
    return error.message;
  }
  if (typeof error === "string" && error) {
    return error;
  }
  const text = String(error);
  return text === "[object Object]" ? "The step failed." : text;
}

/** onBackendEvent subscribes to one of the service's events. */
export function onBackendEvent<T>(name: string, handler: (data: T) => void): () => void {
  return Events.On(name, (event) => handler(event.data as T));
}

export type ProgressEvent = {
  phase: string;
  done?: number;
  total?: number;
  percent?: number;
};

export type ErrorEvent = { message: string };

/** formatBytes is the size a download progress line shows. */
export function formatBytes(bytes: number | undefined): string {
  if (!bytes || bytes <= 0) {
    return "";
  }
  const units = ["B", "kiB", "MiB", "GiB"];
  let value = bytes;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit++;
  }
  return `${value.toFixed(unit === 0 ? 0 : 1)} ${units[unit]}`;
}
