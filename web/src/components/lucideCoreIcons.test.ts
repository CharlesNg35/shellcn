import { describe, expect, it } from "vitest";
import * as coreIcons from "./lucideCoreIcons";
import { toPascalCase } from "./lucideIconRegistry";

const sources = import.meta.glob<string>(
  ["../**/*.{ts,vue}", "!../**/*.test.ts", "!../**/*.spec.ts"],
  { query: "?raw", import: "default", eager: true },
);

const LITERAL_NAMES = [
  /type: ["']lucide["'],?\s*value: ["']([a-z0-9-]+)["']/g,
  /\bicon: ["']([a-z][a-z0-9-]+)["']/g,
  /\bfallback="([a-z0-9-]+)"/g,
];

describe("lucideCoreIcons", () => {
  it("bundles every icon the core names literally, so first paint never waits on one", () => {
    const missing = new Set<string>();
    for (const [file, source] of Object.entries(sources)) {
      for (const pattern of LITERAL_NAMES) {
        for (const [, name] of source.matchAll(pattern)) {
          if (name.startsWith("text-")) continue;
          if (!(toPascalCase(name) in coreIcons))
            missing.add(`${name} (${file})`);
        }
      }
    }
    expect([...missing]).toEqual([]);
  });
});
