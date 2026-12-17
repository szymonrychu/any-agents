import { fileURLToPath } from "node:url";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vitest/config";
import { csp } from "./csp.ts";

export default defineConfig(({ mode }) => ({
  // The mock backend and its scenario switch exist in dev and in the e2e build (mode mock), never in a production build.
  define: { __WITH_MOCK__: JSON.stringify(mode !== "production") },
  plugins: [react(), csp()],
  resolve: {
    alias: { "@": fileURLToPath(new URL("./src", import.meta.url)) },
    // Lit's development build throws "class-field-shadowing" when m3e-form-field intercepts `value` on an m3e-select
    // before its first update (interceptProperty defines an own accessor). The production build has no such check,
    // and that is the build that ships, so dev runs the same one.
    conditions: ["module", "browser", "production"],
  },
  build: {
    target: "es2023",
    sourcemap: false,
    assetsInlineLimit: 0,
    // One stylesheet, loaded before the first paint. With a stylesheet per route, WebKit gives no box to elements that
    // are inserted while the next route's stylesheet loads (a snackbar, buttons); the first layout read in any
    // ResizeObserver callback then creates them, which raises "ResizeObserver loop completed with undelivered notifications".
    cssCodeSplit: false,
  },
  server: { port: 5173, strictPort: true },
  preview: { port: 4173, strictPort: true },
  test: {
    environment: "jsdom",
    server: { deps: { inline: [/@material\/material-color-utilities/] } },
    include: ["src/**/*.test.{ts,tsx}", "scripts/**/*.test.ts"],
    setupFiles: ["./src/test-setup.ts"],
  },
}));
