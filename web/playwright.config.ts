import { execFileSync } from "node:child_process";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { defineConfig, devices } from "@playwright/test";

// Workers re-evaluate this file, so the picked port is pinned in the env they
// inherit. A free port keeps concurrent runs from sharing one dev server.
function freePort(): string {
  return execFileSync(
    process.execPath,
    [
      "-e",
      "const s=require('node:net').createServer().listen(0,'127.0.0.1',()=>{process.stdout.write(String(s.address().port));s.close()})",
    ],
    { encoding: "utf8" },
  );
}

process.env.PLAYWRIGHT_PORT ||= freePort();
const port = process.env.PLAYWRIGHT_PORT;
const baseURL = `http://127.0.0.1:${port}`;
// One bundle per port, so concurrent runs never overwrite each other's.
const outDir = join(tmpdir(), `shellcn-e2e-${port}`);

export default defineConfig({
  testDir: "./e2e",
  fullyParallel: false,
  workers: 1,
  use: { baseURL },
  // A built bundle loads in constant time: a cold dev server compiles modules
  // on first request and reloads the page when it re-optimizes dependencies,
  // which once timed a test out or reloaded it mid-step on a loaded machine.
  webServer: {
    command: `VITE_API=mock pnpm exec vite build --outDir ${outDir} --emptyOutDir --logLevel warn && VITE_API=mock pnpm exec vite preview --outDir ${outDir} --host 127.0.0.1 --port ${port} --strictPort`,
    url: baseURL,
    reuseExistingServer: process.env.PLAYWRIGHT_REUSE === "1",
  },
  projects: [{ name: "chromium", use: { ...devices["Desktop Chrome"] } }],
});
