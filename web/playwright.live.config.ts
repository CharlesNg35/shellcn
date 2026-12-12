import {
  defineConfig,
  devices,
  type ReporterDescription,
} from "@playwright/test";

const baseURL = process.env.LIVE_BASE_URL ?? "http://127.0.0.1:20081";

// Sharded CI jobs emit uniquely named blob reports that a later job merges.
function reporter(): ReporterDescription[] | "list" {
  const blob = process.env.LIVE_BLOB_NAME;
  if (blob) return [["list"], ["blob", { fileName: `report-${blob}.zip` }]];
  if (process.env.CI) return [["list"], ["html", { open: "never" }]];
  return "list";
}

export default defineConfig({
  testDir: "./e2e-live",
  testMatch: /.*\.live\.ts$/,
  globalSetup: "./e2e-live/global-setup.ts",
  fullyParallel: false,
  workers: 1,
  retries: process.env.CI ? 1 : 0,
  failOnFlakyTests: !!process.env.CI,
  timeout: 120_000,
  expect: { timeout: 10_000 },
  reporter: reporter(),
  outputDir: "test-results-live",
  use: {
    baseURL,
    storageState: "e2e-live/.auth/admin.json",
    trace: process.env.CI ? "on-first-retry" : "retain-on-failure",
    video: process.env.LIVE_VIDEO === "on" ? "on" : "retain-on-failure",
    screenshot: "only-on-failure",
  },
  projects: [
    {
      name: "chromium",
      use: {
        ...devices["Desktop Chrome"],
        viewport: { width: 1440, height: 900 },
      },
    },
  ],
});
