import type { State } from "./api";

/**
 * The simple setup only shows the pages it cannot answer by itself. The
 * automatic values for the launch behavior, the account and the DLCs are still
 * written; they are simply not choices the simple run asks for.
 */
export function pageVisible(id: string, state: State, mode: State["mode"]): boolean {
  if (mode !== "simple") {
    return true;
  }
  switch (id) {
    case "requirements":
      // The runtime, the release and the emulator are downloaded automatically
      // for the Steam installations the simple setup uses.
      return state.useEmu;
    case "behavior":
    case "user":
      return false;
    case "launcher":
      // A launcher found in the full archive is already the one to configure:
      // the page only exists to choose another folder when none was found.
      return !state.launcher.detected;
    case "dlcs":
      // The step asks for Steam: the account's owned DLCs cannot be guessed
      // from the installation or selected automatically.
      return state.useEmu && state.hasDlcs;
    default:
      return true;
  }
}
