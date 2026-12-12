import { defineConfig, devices } from "@playwright/test";

const baseURL = process.env.LIVE_BASE_URL ?? "http://127.0.0.1:20081";

export default defineConfig({
  testDir: "./e2e-live",
  testMatch: /.*\.live\.ts$/,
  globalSetup: "./e2e-live/global-setup.ts",
  fullyParallel: false,
  workers: 1,
  retries: 0,
  timeout: 120_000,
  expect: { timeout: 10_000 },
  reporter: process.env.CI ? [["list"], ["html", { open: "never" }]] : "list",
  outputDir: "test-results-live",
  use: {
    baseURL,
    storageState: "e2e-live/.auth/admin.json",
    trace: "retain-on-failure",
    screenshot: "only-on-failure",
    viewport: { width: 1440, height: 900 },
  },
  projects: [{ name: "chromium", use: { ...devices["Desktop Chrome"] } }],
});
