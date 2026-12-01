import { fileURLToPath, URL } from "node:url";
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import wails from "@wailsio/runtime/plugins/vite";

// The kit can live outside this app: Vite resolves the bare imports of the
// files it contains from the directory of the file that imports them, so the
// packages the kit needs are deduped onto this app's node_modules.
const KIT_PACKAGES = [
  "react",
  "react-dom",
  "@mantine/core",
  "@mantine/hooks",
  "@mantine/notifications",
  "@tabler/icons-react",
  "@wailsio/runtime",
];

// https://vitejs.dev/config/
export default defineConfig({
  server: {
    host: "127.0.0.1",
    port: Number(process.env.WAILS_VITE_PORT) || 9245,
    strictPort: true,
    // The project can live on a network drive, where native file watchers do
    // not deliver events: polling keeps HMR and full reloads working there.
    watch: {
      usePolling: true,
      interval: 300,
    },
  },
  resolve: {
    alias: {
      "@ageserver/ui": fileURLToPath(new URL("../../../frontend/src", import.meta.url)),
    },
    dedupe: KIT_PACKAGES,
  },
  plugins: [react(), wails("./bindings")],
});
