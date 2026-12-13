import { describe, expect, it } from "vitest";
import * as coreIcons from "./lucideCoreIcons";
import { toPascalCase } from "./lucideIconRegistry";

const sources = import.meta.glob<string>(
  ["../**/*.{ts,vue}", "!../**/*.test.ts", "!../**/*.spec.ts"],
  { query: "?raw", import: "default", eager: true },
);

// Keys only: the icon modules themselves are never loaded here.
const lucideNames = new Set(
  Object.keys(
    import.meta.glob("./*.mjs", {
      base: "/node_modules/@lucide/vue/dist/esm/icons/",
    }),
  ).map((key) => key.slice(2, -".mjs".length)),
);

// A lucide `value:` may be a ternary or span lines, so every quoted literal in
// the expression is a candidate; comparands such as 'asc' are not icon names
// and drop out against the real Lucide set.
const NAME_SOURCES = [
  /type: ["']lucide["'],?\s*value:([^}]*)/g,
  /\bicon: (["'][a-z][a-z0-9-]+["'])/g,
  /\bfallback=("[a-z0-9-]+")/g,
];

function iconNames(source: string): string[] {
  const names: string[] = [];
  for (const pattern of NAME_SOURCES) {
    for (const [, expression] of source.matchAll(pattern)) {
      for (const [, name] of expression.matchAll(
        /["']([a-z][a-z0-9-]*)["']/g,
      )) {
        if (lucideNames.has(name)) names.push(name);
      }
    }
  }
  return names;
}

function missingFromCore(files: string[]): string[] {
  const missing = new Set<string>();
  for (const file of files) {
    for (const name of iconNames(sources[file] ?? "")) {
      if (!(toPascalCase(name) in coreIcons)) missing.add(`${name} (${file})`);
    }
  }
  return [...missing];
}

// Glob keys are relative to this folder (src/components); resolve them from src.
function resolve(fromDir: string, spec: string): string {
  const parts = fromDir.split("/").filter(Boolean);
  for (const part of spec.split("/")) {
    if (part === "..") parts.pop();
    else if (part !== ".") parts.push(part);
  }
  return parts.join("/");
}

const keyBySrcPath = new Map(
  Object.keys(sources).map((key) => [resolve("components", key), key]),
);

// The views a first visit paints, plus every component they import statically.
function shellFiles(): string[] {
  const seen = new Set<string>();
  const queue = [
    "components/AppShell.vue",
    "views/LoginView.vue",
    "views/HomeView.vue",
  ];
  while (queue.length) {
    const path = queue.pop()!;
    const key = keyBySrcPath.get(path);
    if (seen.has(path) || !key) continue;
    seen.add(path);
    const dir = path.slice(0, path.lastIndexOf("/"));
    for (const [, spec] of sources[key]!.matchAll(
      /^import \w+ from "(\.{1,2}\/[^"]+\.vue)"/gm,
    )) {
      queue.push(resolve(dir, spec!));
    }
  }
  return [...seen].map((path) => keyBySrcPath.get(path)!);
}

describe("lucideCoreIcons", () => {
  it("bundles every icon the shell, login and home render, so first paint never waits on one", () => {
    const files = shellFiles();
    expect(files).toContain("./ThemeToggle.vue");
    expect(missingFromCore(files)).toEqual([]);
  });

  it("bundles every icon the core names literally", () => {
    expect(missingFromCore(Object.keys(sources))).toEqual([]);
  });
});
