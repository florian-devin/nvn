import js from "@eslint/js";
import globals from "globals";
import reactHooks from "eslint-plugin-react-hooks";
import tseslint from "typescript-eslint";

export default tseslint.config(
  { ignores: ["dist", "node_modules", "test-results", "playwright-report"] },
  {
    extends: [js.configs.recommended, ...tseslint.configs.recommended],
    files: ["**/*.{ts,tsx}"],
    languageOptions: {
      ecmaVersion: 2020,
      globals: { ...globals.browser, ...globals.node },
    },
    plugins: { "react-hooks": reactHooks },
    rules: {
      ...reactHooks.configs.recommended.rules,
      // Offline guarantee (REQ-GEN-003): no absolute URLs in source code.
      "no-restricted-syntax": [
        "error",
        {
          selector: "Literal[value=/^(https?:)?\\/\\/(?!www\\.w3\\.org\\/)/]",
          message: "nvn must not reference remote URLs (REQ-GEN-003).",
        },
      ],
    },
  },
  {
    // Playwright fixtures call `use`, which is not a React hook.
    files: ["e2e/**"],
    rules: { "react-hooks/rules-of-hooks": "off" },
  },
);
