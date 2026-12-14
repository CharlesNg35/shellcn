import { appendFileSync, mkdirSync } from "node:fs";
import { join } from "node:path";
import type { Locator, Page } from "@playwright/test";
import { a11yViolations } from "./a11y";
import { live } from "./env";
import { liveShot } from "./screens";
import { expect } from "./smoke";

// Measures detail pages and forms as a user meets them: time from the click
// to settled data, DOM size, serious/critical axe findings, and screenshots in
// both themes at 1440 and 1024 px. Each run appends one JSON line per page to
// LIVE_METRICS (default tmp/reports/detail-forms-pro.metrics.jsonl).

export const phase = process.env.LIVE_PHASE ?? "run";

export const metricsFile =
  process.env.LIVE_METRICS ??
  join(live.root, "tmp", "reports", "detail-forms-pro.metrics.jsonl");

mkdirSync(join(metricsFile, ".."), { recursive: true });

export interface Metric {
  page: string;
  openMs?: number;
  domNodes?: number;
  a11y?: string[];
  [extra: string]: unknown;
}

export function record(metric: Metric): void {
  appendFileSync(metricsFile, JSON.stringify({ phase, ...metric }) + "\n");
}

export async function settled(scope: Locator): Promise<void> {
  await expect(scope.locator(".p-skeleton, [aria-busy='true']")).toHaveCount(
    0,
    { timeout: 20_000 },
  );
}

export async function timed(action: () => Promise<void>): Promise<number> {
  const start = Date.now();
  await action();
  return Date.now() - start;
}

export async function domNodes(scope: Locator): Promise<number> {
  return scope.evaluate((el) => el.querySelectorAll("*").length);
}

export async function axe(page: Page, include: string): Promise<string[]> {
  return (await a11yViolations(page, { include })).map(
    (v) => `${v.impact} ${v.id}: ${v.targets.slice(0, 2).join(", ")}`,
  );
}

export async function shots(page: Page, name: string): Promise<void> {
  for (const width of [1440, 1024]) {
    await page.setViewportSize({ width, height: 900 });
    await page.waitForTimeout(150);
    await liveShot(page, `${phase}-${name}-${width}`);
  }
  await page.setViewportSize({ width: 1440, height: 900 });
}
