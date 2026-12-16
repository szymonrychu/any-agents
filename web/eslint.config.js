import js from "@eslint/js";
import globals from "globals";
import reactHooks from "eslint-plugin-react-hooks";
import tseslint from "typescript-eslint";

export default tseslint.config(
  { ignores: ["dist", "dist-mock", "src/api/generated", "public", "node_modules", "test-results", "playwright-report", "e2e/shots"] },
  js.configs.recommended,
  ...tseslint.configs.recommended,
  {
    files: ["**/*.{ts,tsx}"],
    languageOptions: { globals: { ...globals.browser } },
    plugins: { "react-hooks": reactHooks },
    rules: {
      ...reactHooks.configs.recommended.rules,
      "@typescript-eslint/consistent-type-imports": "error",
    },
  },
  {
    files: ["*.{js,ts,mjs}", "scripts/**", "playwright.config.ts", "vite.config.ts", "csp.ts"],
    languageOptions: { globals: { ...globals.node } },
  },
  {
    // Only src/ui may touch the Material web components.
    files: ["**/*.{ts,tsx}"],
    ignores: ["src/ui/**"],
    rules: {
      "no-restricted-imports": [
        "error",
        {
          patterns: [
            {
              group: ["@m3e/*", "@m3e/**"],
              message: "Only src/ui may import @m3e/*. Use a component from @/ui.",
            },
          ],
        },
      ],
    },
  },
);
