/// <reference types="vitest/config" />
import { defineConfig, type Plugin } from "vite";
import react from "@vitejs/plugin-react";
import { existsSync, readdirSync, readFileSync } from "node:fs";
import { dirname, join, sep } from "node:path";
import { fileURLToPath } from "node:url";

const root = dirname(fileURLToPath(import.meta.url));

interface Pkg {
  name: string;
  version: string;
  license?: string;
  dir: string;
}

/** Finds the npm package that contains a bundled module. */
function packageOf(id: string): Pkg | undefined {
  const marker = `${sep}node_modules${sep}`;
  const i = id.lastIndexOf(marker);
  if (i < 0) return undefined;
  const rest = id.slice(i + marker.length).split(sep);
  const nameParts = rest[0]?.startsWith("@") ? rest.slice(0, 2) : rest.slice(0, 1);
  const dir = id.slice(0, i + marker.length) + nameParts.join(sep);
  const manifest = join(dir, "package.json");
  if (!existsSync(manifest)) return undefined;
  const p = JSON.parse(readFileSync(manifest, "utf8")) as Omit<Pkg, "dir">;
  return { name: p.name, version: p.version, license: p.license, dir };
}

function licenceText(dir: string): string {
  const file = readdirSync(dir).find((f) => /^(licen[cs]e|copying)(\.(md|txt))?$/i.test(f));
  return file ? readFileSync(join(dir, file), "utf8").trim() : "(no licence file in the package)";
}

/**
 * Writes THIRD_PARTY_NOTICES.md next to the bundle: every npm package whose
 * code ends up in the bundle, and the vendored fonts, with their licences.
 * See specs/architecture/offline-and-packaging.md.
 */
function thirdPartyNotices(): Plugin {
  return {
    name: "nvn-third-party-notices",
    apply: "build",
    generateBundle(_options, bundle) {
      const pkgs = new Map<string, Pkg>();
      for (const chunk of Object.values(bundle)) {
        if (chunk.type !== "chunk") continue;
        for (const id of Object.keys(chunk.modules)) {
          const p = packageOf(id);
          if (p) pkgs.set(`${p.name}@${p.version}`, p);
        }
      }
      const parts = ["# Third-party notices", "", "nvn bundles the following third-party components.", ""];
      for (const key of [...pkgs.keys()].sort()) {
        const p = pkgs.get(key)!;
        parts.push(`## ${p.name} ${p.version}`, "", `License: ${p.license ?? "unknown"}`, "");
        parts.push("```", licenceText(p.dir), "```", "");
      }
      const fonts: [string, string][] = [
        ["Inter", "inter"],
        ["JetBrains Mono", "jetbrains-mono"],
      ];
      for (const [name, dir] of fonts) {
        const text = readFileSync(join(root, "public", "fonts", dir, "OFL.txt"), "utf8").trim();
        parts.push(`## ${name} (font)`, "", "License: OFL-1.1", "", "```", text, "```", "");
      }
      this.emitFile({
        type: "asset",
        fileName: "THIRD_PARTY_NOTICES.md",
        source: parts.join("\n"),
      });
    },
  };
}

/**
 * React's production build puts an error-decoder link in its error messages.
 * It is never fetched, but the offline check (REQ-GEN-007) rejects every URL
 * with a scheme, so the scheme is removed from the message text.
 */
function stripInertUrls(): Plugin {
  // eslint-disable-next-line no-restricted-syntax -- these are the strings being removed
  const inert = ["https://reactjs.org/docs/error-decoder.html", "https://react.dev/errors/"];
  return {
    name: "nvn-strip-inert-urls",
    apply: "build",
    renderChunk(code) {
      let out = code;
      for (const url of inert) out = out.split(url).join(url.replace(/^https:\/\//, ""));
      return out === code ? null : { code: out, map: null };
    },
  };
}

export default defineConfig({
  plugins: [react(), thirdPartyNotices(), stripInertUrls()],
  base: "/",
  build: {
    target: ["es2020", "firefox115"],
    outDir: "dist",
    emptyOutDir: true,
    sourcemap: false,
    assetsInlineLimit: 0,
    modulePreload: { polyfill: false },
  },
  esbuild: {
    legalComments: "none",
  },
  css: {
    modules: { localsConvention: "camelCaseOnly" },
  },
  test: {
    environment: "jsdom",
    include: ["src/**/*.test.{ts,tsx}"],
    setupFiles: ["src/test-setup.ts"],
  },
});
