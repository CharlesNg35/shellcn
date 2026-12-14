import type { Page } from "@playwright/test";
import { live } from "./env";
import { pageApi as api } from "./fixtures";
import { expect } from "./smoke";

export const pg = live.targets.postgres;

// Seeds PostgreSQL connections through the API, a few at a time.

export async function seed(
  page: Page,
  prefix: string,
  from: number,
  to: number,
) {
  const ids: string[] = [];
  for (let i = from; i < to; i += 25) {
    const batch = Array.from({ length: Math.min(25, to - i) }, (_, k) => i + k);
    const made = await Promise.all(
      batch.map((n) =>
        api<{ id: string }>(page, "POST", "/connections", {
          name: `${prefix}-${String(n).padStart(4, "0")}`,
          protocol: "postgresql",
          transport: "direct",
          config: {
            host: pg.host,
            port: pg.port,
            database: pg.database,
            username: pg.user,
            password: pg.password,
          },
          preserveCredentials: [],
          recording: {},
          environment: n % 10 === 0 ? "prod" : "dev",
        }),
      ),
    );
    ids.push(...made.map((c) => c.id));
  }
  return ids;
}

export async function sidebarReady(
  page: Page,
): Promise<{ readyMs: number; fcpMs: number }> {
  const started = Date.now();
  await page.goto("/");
  await expect(page.locator('[data-test="connection-count"]')).toBeVisible();
  const readyMs = Date.now() - started;
  const fcpMs = await page.evaluate(
    () =>
      performance.getEntriesByName("first-contentful-paint")[0]?.startTime ??
      -1,
  );
  return { readyMs, fcpMs: Math.round(fcpMs) };
}
