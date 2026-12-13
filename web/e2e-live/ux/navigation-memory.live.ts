import type { Page } from "@playwright/test";
import { live } from "../env";
import { pageApi, selectConnection, uniqueName } from "../fixtures";
import { measureMemory, type MemorySample } from "../heap";
import { expect, main, test } from "../smoke";

const pg = live.targets.postgres;
const CYCLES = 30;
const SAMPLE_AT = new Set([1, 5, 15, 30]);

// Every top-level page, reached the way a user does: the sidebar menu, then
// the links on Settings. Names match case-insensitively so a relabel such as
// "My activity" does not stall the loop.
const SIDEBAR_PAGES: [RegExp, RegExp][] = [
  [/^credentials$/i, /\/credentials$/],
  [/^recordings$/i, /\/recordings$/],
  [/^settings$/i, /\/settings$/],
];
const SETTINGS_PAGES: [RegExp, RegExp][] = [
  [/^my profile/i, /\/settings\/profile$/],
  [/^my activity/i, /\/settings\/activity$/],
  [/^ai providers/i, /\/settings\/ai$/],
  [/^users/i, /\/settings\/users$/],
  [/^protocols/i, /\/settings\/protocols$/],
];

async function settle(page: Page, url: RegExp): Promise<void> {
  await expect(page).toHaveURL(url);
  await expect(main(page)).toBeVisible();
  await page.waitForTimeout(100);
}

async function sidebarLink(page: Page, name: RegExp, url: RegExp) {
  await page
    .getByRole("complementary")
    .getByRole("link", { name })
    .first()
    .click();
  await settle(page, url);
}

async function cycle(page: Page, connections: string[]): Promise<number> {
  let navigations = 0;
  await page
    .getByRole("link", { name: /^shellcn$/i })
    .first()
    .click();
  await settle(page, /\/$/);
  navigations++;
  for (const [name, url] of SIDEBAR_PAGES) {
    await sidebarLink(page, name, url);
    navigations++;
  }
  for (const [name, url] of SETTINGS_PAGES) {
    await main(page).getByRole("link", { name }).first().click();
    await settle(page, url);
    await sidebarLink(page, /^settings$/i, /\/settings$/);
    navigations += 2;
  }
  for (const name of connections) {
    await selectConnection(page, name, { goto: false });
    await settle(page, /\/c\//);
    navigations++;
  }
  await page.getByRole("searchbox", { name: "Filter connections" }).fill("");
  return navigations;
}

test("app navigation reaches a memory plateau instead of growing", async ({
  page,
}, testInfo) => {
  test.setTimeout(900_000);
  page.setDefaultTimeout(15_000);
  await page.goto("/");
  const prefix = uniqueName("live-nav");
  const connections = [1, 2, 3].map((i) => `${prefix}-${i}`);
  for (const name of connections)
    await pageApi(page, "POST", "/connections", {
      name,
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
    });
  await page.reload();

  const samples: (MemorySample & { cycle: number; navigations: number })[] = [];
  let navigations = 0;
  for (let i = 1; i <= CYCLES; i++) {
    navigations += await cycle(page, connections);
    if (!SAMPLE_AT.has(i)) continue;
    await page
      .getByRole("link", { name: /^shellcn$/i })
      .first()
      .click();
    await settle(page, /\/$/);
    samples.push({ cycle: i, navigations, ...(await measureMemory(page)) });
  }
  await testInfo.attach("navigation-memory.json", {
    body: JSON.stringify(samples, null, 2),
    contentType: "application/json",
  });
  console.log(JSON.stringify(samples));

  // The first cycles warm caches; after that the app must hold steady.
  const settled = samples.find((s) => s.cycle === 15)!;
  const last = samples.at(-1)!;
  expect(navigations).toBeGreaterThanOrEqual(50);
  expect(last.nodes - settled.nodes).toBeLessThan(settled.nodes * 0.05);
  expect(last.listeners - settled.listeners).toBeLessThan(20);
  expect(last.detachedNodes - settled.detachedNodes).toBeLessThan(50);
  expect(last.heapMB - settled.heapMB).toBeLessThan(2);
});
