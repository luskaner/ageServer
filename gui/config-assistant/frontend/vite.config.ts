import { fileURLToPath, URL } from "node:url";
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import wails from "@wailsio/runtime/plugins/vite";

// The kit lives outside this app: its bare imports are deduped onto this app's
// node_modules, because Vite resolves them from the file that imports them.
const KIT_PACKAGES = [
  "react",
  "react-dom",
  "@mantine/core",
  "@mantine/hooks",
  "@mantine/notifications",
  "@tabler/icons-react",
  "@wailsio/runtime",
];

// The configuration assistant uses 9244: the server configurator has 9245, the
// launcher 9246, the launcher's editor 9247 and the manager's 9248, so all of
// them can be open at once.
export default defineConfig({
  server: {
    host: "127.0.0.1",
    port: Number(process.env.WAILS_VITE_PORT) || 9244,
    strictPort: true,
    watch: {
      usePolling: true,
      interval: 300,
    },
  },
  resolve: {
    alias: {
      "@ageserver/ui": fileURLToPath(new URL("../../frontend/src", import.meta.url)),
    },
    dedupe: KIT_PACKAGES,
  },
  plugins: [react(), wails("./bindings")],
});
