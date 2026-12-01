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

// https://vitejs.dev/config/
export default defineConfig({
  server: {
    host: "127.0.0.1",
    // The configuration window uses 9245, so both can be open at once.
    port: Number(process.env.WAILS_VITE_PORT) || 9246,
    strictPort: true,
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
