import type { State } from "./api";

/** Run performs a call that reports its own failure above the page. */
export type Run = (label: string, action: () => Promise<State>) => Promise<State | null>;

/** Commit performs a call whose failure is the page's own (a refused path). */
export type Commit = (action: () => Promise<State>) => Promise<void>;
