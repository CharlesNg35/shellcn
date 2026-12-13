// Fails when the first paint (every asset index.html loads or preloads)
// grows past its gzip budget, so heavy code can't creep onto the initial load.
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { gzipSync } from "node:zlib";

// Raised from 200 for the global Escape and focus handling of dialogs, drawers
// and popovers, which must be in place before the first overlay opens.
const BUDGET_KIB = 202;

const dist = new URL("../dist/", import.meta.url).pathname;
const html = readFileSync(join(dist, "index.html"), "utf8");
const assets = [
  ...new Set(
    [...html.matchAll(/(?:src|href)="\/(assets\/[^"]+)"/g)].map((m) => m[1]),
  ),
];

const sizes = assets
  .map((file) => {
    const bytes = readFileSync(join(dist, file));
    return { file, gzip: gzipSync(bytes, { level: 9 }).length };
  })
  .sort((a, b) => b.gzip - a.gzip);

const kib = (n) => (n / 1024).toFixed(1);
const total = sizes.reduce((sum, s) => sum + s.gzip, 0);
const line = `initial load: ${assets.length} files, ${kib(total)} KiB gzip (budget ${BUDGET_KIB} KiB)`;

if (total > BUDGET_KIB * 1024) {
  console.error(`✗ ${line}`);
  console.error("Largest initial assets:");
  for (const { file, gzip } of sizes.slice(0, 10)) {
    console.error(`  ${kib(gzip).padStart(7)} KiB  ${file}`);
  }
  console.error(
    "Lazy-load the new code, or raise BUDGET_KIB in web/scripts/bundle-budget.mjs with a reason.",
  );
  process.exit(1);
}
console.log(`✓ ${line}`);
