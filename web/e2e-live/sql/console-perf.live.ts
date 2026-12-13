import { createHash } from "node:crypto";
import { loadavg } from "node:os";
import type { Page } from "@playwright/test";
import { docker, targetContainer } from "../docker";
import { live } from "../env";
import { megabytes, measureHeap } from "../heap";
import {
  closeAllWorkbenchTabs,
  openSqlTab,
  openWorkspace,
} from "../lifecycle-helpers";
import { createConnection, expect, test, uniqueName } from "../fixtures";
import { expandTree } from "../smoke";
import { perfSpec } from "../perf";

perfSpec();

test.describe.configure({ mode: "serial" });

const pg = live.targets.postgres;
const name = uniqueName("live-console-perf");
const BENCH_TABLES = 500;

function psql(sql: string): string {
  return docker(
    "exec",
    targetContainer("postgres"),
    "psql",
    "-U",
    pg.user,
    "-d",
    pg.database,
    "-tAc",
    sql,
  );
}

function main(page: Page) {
  return page.getByRole("main");
}

function editor(page: Page) {
  return main(page).getByRole("textbox", { name: "SQL editor" });
}

async function write(page: Page, text: string): Promise<void> {
  await editor(page).click({ position: { x: 8, y: 8 } });
  await page.keyboard.press("ControlOrMeta+a");
  await page.keyboard.insertText(text);
  await page.keyboard.press("Escape");
}

// Old routes return a bare item list, catalogs wrap it in { items }.
function completionCount(body: unknown): number {
  if (Array.isArray(body)) return body.length;
  return (body as { items?: unknown[] }).items?.length ?? 0;
}

function quantiles(values: number[]) {
  const sorted = [...values].sort((a, b) => a - b);
  const at = (q: number) =>
    Math.round(
      sorted[Math.min(sorted.length - 1, Math.floor(q * sorted.length))] * 10,
    ) / 10;
  return { p50: at(0.5), p95: at(0.95), max: at(1), n: sorted.length };
}

function report(key: string, value: unknown): void {
  test
    .info()
    .annotations.push({ type: key, description: JSON.stringify(value) });
  console.log(`consoles-perf ${key} ${JSON.stringify(value)}`);
}

// Keydown to the frame after the editor updated: what a typist feels.
async function installKeyLatency(page: Page): Promise<void> {
  await page.evaluate(() => {
    const samples: number[] = [];
    (window as unknown as { __keyLatency: number[] }).__keyLatency = samples;
    document.addEventListener(
      "keydown",
      (event) => {
        const start = event.timeStamp;
        requestAnimationFrame(() =>
          setTimeout(() => samples.push(performance.now() - start), 0),
        );
      },
      { capture: true },
    );
  });
}

async function keyLatency(page: Page): Promise<number[]> {
  return page.evaluate(
    () => (window as unknown as { __keyLatency: number[] }).__keyLatency,
  );
}

test.beforeAll(async ({ browser }) => {
  const sql = [`CREATE SCHEMA IF NOT EXISTS bench;`];
  for (let i = 0; i < BENCH_TABLES; i++) {
    const t = `bench.bench_t${String(i).padStart(3, "0")}`;
    sql.push(
      `CREATE TABLE IF NOT EXISTS ${t} (id bigserial primary key, name text, amount numeric(12,2), created_at timestamptz default now(), payload jsonb, flag boolean);`,
    );
  }
  docker(
    "exec",
    targetContainer("postgres"),
    "psql",
    "-q",
    "-U",
    pg.user,
    "-d",
    pg.database,
    "-c",
    sql.join("\n"),
  );
  const page = await browser.newPage();
  await createConnection(page, "PostgreSQL", name, {
    host: pg.host,
    port: pg.port,
    database: pg.database,
    username: pg.user,
    password: pg.password,
    read_only: { toggle: false },
  });
  await page.close();
});

test.afterAll(() => {
  psql("DROP SCHEMA IF EXISTS bench CASCADE");
});

test("console perf: open, type, complete, stream, cancel, cycle", async ({
  page,
}) => {
  test.setTimeout(1_200_000);
  const requests: string[] = [];
  page.on("request", (r) => {
    if (r.resourceType() === "fetch" || r.resourceType() === "xhr")
      requests.push(`${r.method()} ${new URL(r.url()).pathname}`);
  });
  await page.goto("/");
  await openWorkspace(page, name);
  await expandTree(page, ["Databases"]);
  requests.length = 0;
  const opened = Date.now();
  await openSqlTab(page, "shop");
  const completion = page.waitForResponse(/completion/);
  const completionResponse = await completion;
  const completionBody = await completionResponse.body();
  const openMs = Date.now() - opened;
  await page.waitForTimeout(1000);
  report("open", {
    ms: openMs,
    requests: requests.length,
    list: requests,
    completionBytes: completionBody.length,
    completionItems: completionCount(JSON.parse(completionBody.toString())),
  });

  // Autocomplete against 500 tables.
  const completeSamples: number[] = [];
  const offered: string[][] = [];
  for (const prefix of ["bench.bench_t49", "bench.bench_t00", "custo"]) {
    await write(page, "SELECT * FROM ");
    await page.keyboard.press("ControlOrMeta+End");
    await page.keyboard.type(prefix.slice(0, -1), { delay: 20 });
    await page.keyboard.press("Escape");
    const started = await page.evaluate(() => performance.now());
    await page.keyboard.type(prefix.slice(-1));
    const tooltip = main(page).locator(".cm-tooltip-autocomplete");
    const visible = await tooltip
      .waitFor({ timeout: 3000 })
      .then(() => true)
      .catch(() => false);
    const ended = await page.evaluate(() => performance.now());
    if (visible) completeSamples.push(ended - started);
    offered.push(
      visible
        ? (await tooltip.locator("li").allTextContents()).slice(0, 5)
        : ["<none>"],
    );
    await page.keyboard.press("Escape");
  }
  report("autocomplete", { ...quantiles(completeSamples), offered });

  // Keystroke latency in a 5k-line script.
  const script = Array.from(
    { length: 5000 },
    (_, i) =>
      `SELECT id, name, amount FROM bench.bench_t${String(i % 500).padStart(3, "0")} WHERE id = ${i};`,
  ).join("\n");
  await write(page, script);
  await page.keyboard.press("ControlOrMeta+End");
  await installKeyLatency(page);
  await page.keyboard.type(
    "\nSELECT name, amount FROM bench.bench_t001 WHERE flag",
    { delay: 25 },
  );
  await page.keyboard.press("Escape");
  await page.waitForTimeout(300);
  report("keystroke-5k", quantiles(await keyLatency(page)));

  // 100k-row result, run several times (each with its own first row, so a
  // previous result never counts) with the machine load recorded.
  const run = main(page).getByRole("button", {
    name: "Run query",
    exact: true,
  });
  const firstRows: number[] = [];
  const dones: number[] = [];
  for (let i = 5; i >= 1; i--) {
    await write(
      page,
      `SELECT g AS id, md5(g::text) AS hash FROM generate_series(${i}, ${99_999 + i}) g`,
    );
    const firstCell = main(page)
      .getByRole("table")
      .last()
      .getByRole("cell", {
        name: createHash("md5").update(String(i)).digest("hex"),
      });
    const t0 = Date.now();
    await page.keyboard.press("ControlOrMeta+Enter");
    await firstCell.waitFor({ timeout: 60_000 });
    firstRows.push(Date.now() - t0);
    await expect(run).toBeEnabled({ timeout: 60_000 });
    dones.push(Date.now() - t0);
  }
  const firstRow = quantiles(firstRows);
  const done = quantiles(dones);
  const rowsShown = await main(page)
    .locator(
      '[data-test="query-result-limited"], [data-test="query-row-count"]',
    )
    .first()
    .textContent()
    .catch(() => "");
  report("stream-100k", {
    firstRowMs: firstRow,
    doneMs: done,
    load1: loadavg()[0],
    rowsShown,
  });

  // Cancel a long statement.
  await write(page, "SELECT pg_sleep(30) AS slept");
  await page.keyboard.press("ControlOrMeta+Enter");
  const cancel = main(page)
    .getByRole("button", { name: /^Cancel/ })
    .first();
  await expect(cancel).toBeEnabled();
  await page.waitForTimeout(500);
  const c0 = Date.now();
  await cancel.click();
  await expect(run).toBeEnabled({ timeout: 30_000 });
  const cancelUi = Date.now() - c0;
  let serverGoneMs = -1;
  for (let i = 0; i < 50; i++) {
    const active = psql(
      "SELECT count(*) FROM pg_stat_activity WHERE query LIKE 'SELECT pg_sleep(30)%' AND state = 'active'",
    );
    if (active === "0") {
      serverGoneMs = Date.now() - c0;
      break;
    }
    await page.waitForTimeout(100);
  }
  report("cancel", { uiMs: cancelUi, serverGoneMs });

  // 30 open/close cycles of the console tab.
  await closeAllWorkbenchTabs(page);
  const cdp = await page.context().newCDPSession(page);
  const counters = async () => {
    const heap = await measureHeap(page);
    const dom = (await cdp.send("Memory.getDOMCounters")) as {
      nodes: number;
      jsEventListeners: number;
    };
    return {
      heapMB: megabytes(heap.usedBytes),
      nodes: dom.nodes,
      listeners: dom.jsEventListeners,
    };
  };
  const cycle = async () => {
    await openSqlTab(page, "shop");
    await write(page, "SELECT 1 AS one");
    await page.keyboard.press("ControlOrMeta+Enter");
    await expect(
      main(page)
        .getByRole("table")
        .last()
        .getByRole("cell", { name: "1", exact: true }),
    ).toBeVisible();
    await closeAllWorkbenchTabs(page);
  };
  await cycle();
  const base = await counters();
  const samples: Record<number, unknown> = {};
  for (let i = 1; i <= 30; i++) {
    await cycle();
    if (i === 10 || i === 30) samples[i] = await counters();
  }
  await cdp.detach();
  report("cycles-30", { base, ...samples });
});
