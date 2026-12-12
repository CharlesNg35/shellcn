import { execFileSync } from "node:child_process";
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

export default defineConfig({
  testDir: "./e2e",
  fullyParallel: false,
  workers: 1,
  use: { baseURL },
  webServer: {
    command: `VITE_API=mock pnpm run dev --host 127.0.0.1 --port ${port} --strictPort`,
    url: baseURL,
    reuseExistingServer: process.env.PLAYWRIGHT_REUSE === "1",
  },
  projects: [{ name: "chromium", use: { ...devices["Desktop Chrome"] } }],
});
