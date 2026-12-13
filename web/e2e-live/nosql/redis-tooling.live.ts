import type { Page } from "@playwright/test";
import { docker, targetContainer } from "../docker";
import { live } from "../env";
import {
  createConnection,
  expect,
  openConnection,
  test,
  uniqueName,
} from "../fixtures";
import { startPerf } from "../perf";
import { snap, snapCurrent } from "../snap";

// These keys live in their own databases so the seed in database 0 and the
// other Redis specs are never touched.
const db = 8;
const bigDb = 9;
const connection = uniqueName("live-redis-tools");
const readOnly = uniqueName("live-redis-ro");

function redisCli(database: number, ...commands: string[]): string {
  return docker(
    "exec",
    "-i",
    targetContainer("redis"),
    "sh",
    "-c",
    `printf '%s\\n' "$@" | redis-cli -n ${database}`,
    "redis-cli",
    ...commands,
  ).trim();
}

const main = (page: Page) => page.getByRole("main");

async function openDb(page: Page, database: number): Promise<void> {
  await openConnection(page, connection);
  await main(page).getByRole("combobox", { name: "Database" }).click();
  await page
    .getByRole("option", { name: new RegExp(`^Database ${database}\\b`) })
    .click();
  await main(page).getByRole("tab", { name: "Keys" }).click();
}

async function openKey(page: Page, key: string): Promise<void> {
  await openDb(page, db);
  await main(page).getByRole("textbox", { name: "Filter keys" }).fill(key);
  await main(page).getByTitle(key, { exact: true }).click();
  await expect(main(page).getByText(key, { exact: true }).last()).toBeVisible();
}

async function keyAction(page: Page, label: string): Promise<void> {
  await main(page).getByRole("button", { name: "Key actions" }).click();
  await page.getByRole("menuitem", { name: label }).click();
}

test.beforeAll(async ({ browser }) => {
  redisCli(
    db,
    "FLUSHDB",
    "SET tools:ttl v",
    "SET tools:conflict original",
    "SET tools:rename r",
    "SET tools:copy c",
    "SET item:1 a",
    "SET item:2 b",
    "SET item:10 c",
  );
  const page = await browser.newPage();
  await createConnection(page, "Redis", connection, {
    host: live.targets.redis.host,
    port: live.targets.redis.port,
    read_only: { toggle: false },
  });
  await createConnection(page, "Redis", readOnly, {
    host: live.targets.redis.host,
    port: live.targets.redis.port,
    read_only: { toggle: true },
  });
  await page.close();
});

test.afterAll(() => {
  redisCli(db, "FLUSHDB");
  redisCli(bigDb, "FLUSHDB");
});

test("redis: keys list in natural order", async ({ page }) => {
  await openDb(page, db);
  await main(page).getByRole("textbox", { name: "Filter keys" }).fill("item:*");
  const leaves = main(page).locator('[data-test="kv-row"][aria-selected]');
  await expect(leaves).toHaveCount(3);
  await expect(leaves).toHaveText([/^1(?!\d)/, /^2(?!\d)/, /^10(?!\d)/]);
});

test("redis: the expiry is set, shown and removed from the key menu", async ({
  page,
}) => {
  await openKey(page, "tools:ttl");
  await expect(main(page).getByText("no expiry")).toBeVisible();
  await keyAction(page, "Set expiry…");
  const dialog = page.getByRole("dialog", { name: "Key expiry" });
  await dialog.getByText("Expires in").click();
  await dialog.getByRole("spinbutton", { name: "Expiry amount" }).fill("2");
  await snapCurrent(page, "ttl dialog");
  await dialog.getByRole("button", { name: "Apply" }).click();
  await expect(
    main(page).getByText(/expires in 1h 59m|expires in 2h/),
  ).toBeVisible();
  const ttl = Number(redisCli(db, "TTL tools:ttl"));
  expect(ttl).toBeGreaterThan(7000);
  expect(ttl).toBeLessThanOrEqual(7200);

  await keyAction(page, "Set expiry…");
  await dialog.getByText("Never expires").click();
  await dialog.getByRole("button", { name: "Apply" }).click();
  await expect(main(page).getByText("no expiry")).toBeVisible();
  expect(redisCli(db, "TTL tools:ttl")).toBe("-1");
});

test("redis: rename and duplicate keep the value and never clobber a key", async ({
  page,
  issues,
}) => {
  issues.allow(/status of 409 \(Conflict\)/);
  await openKey(page, "tools:rename");
  await keyAction(page, "Rename…");
  const rename = page.getByRole("dialog", { name: "Rename key" });
  await rename
    .getByRole("textbox", { name: "New key name" })
    .fill("tools:copy");
  await rename.getByRole("button", { name: "Rename" }).click();
  await expect(page.getByText(/already exists|exists/).last()).toBeVisible();
  expect(redisCli(db, "GET tools:copy")).toBe("c");

  await rename
    .getByRole("textbox", { name: "New key name" })
    .fill("tools:renamed");
  await rename.getByRole("button", { name: "Rename" }).click();
  await expect(
    main(page).getByText("tools:renamed", { exact: true }).last(),
  ).toBeVisible();
  expect(redisCli(db, "EXISTS tools:rename")).toBe("0");
  expect(redisCli(db, "GET tools:renamed")).toBe("r");

  await keyAction(page, "Duplicate…");
  const dup = page.getByRole("dialog", { name: "Duplicate key" });
  await expect(dup.getByRole("textbox")).toHaveValue("tools:renamed:copy");
  await dup.getByRole("button", { name: "Duplicate" }).click();
  await expect(
    main(page).getByText("tools:renamed:copy", { exact: true }).last(),
  ).toBeVisible();
  expect(redisCli(db, "GET tools:renamed:copy")).toBe("r");
});

test("redis: a save over someone else's change asks, then reloads or overwrites", async ({
  page,
  issues,
}) => {
  issues.allow(/status of 409 \(Conflict\)/);
  test.slow();
  await openKey(page, "tools:conflict");
  const editor = main(page).locator(".cm-content").last();

  await editor.click();
  await page.keyboard.press("ControlOrMeta+a");
  await page.keyboard.insertText("mine");
  redisCli(db, "SET tools:conflict theirs");
  await main(page).getByRole("button", { name: "Save", exact: true }).click();
  const dialog = page.getByRole("dialog", {
    name: "This key changed since you opened it",
  });
  await expect(dialog).toBeVisible();
  await snapCurrent(page, "conflict dialog");
  await dialog.getByRole("button", { name: "Reload" }).click();
  await expect(editor).toHaveText("theirs");
  expect(redisCli(db, "GET tools:conflict")).toBe("theirs");

  await editor.click();
  await page.keyboard.press("ControlOrMeta+a");
  await page.keyboard.insertText("mine");
  redisCli(db, "SET tools:conflict again");
  await main(page).getByRole("button", { name: "Save", exact: true }).click();
  await dialog.getByRole("button", { name: "Overwrite" }).click();
  await expect(page.getByText("Key saved").last()).toBeVisible();
  expect(redisCli(db, "GET tools:conflict")).toBe("mine");
});

test("redis: a read-only connection disables every write and says why", async ({
  page,
}) => {
  await openConnection(page, readOnly);
  await main(page).getByRole("tab", { name: "Keys" }).click();
  await main(page).getByRole("textbox", { name: "Filter keys" }).fill("user:*");
  await main(page)
    .getByText(/^user:/)
    .first()
    .click();

  await expect(main(page).getByRole("button", { name: "New" })).toBeDisabled();
  await expect(
    main(page).getByRole("button", { name: "Delete", exact: true }),
  ).toBeDisabled();
  await expect(
    main(page).getByRole("button", { name: "Save", exact: true }),
  ).toHaveCount(0);
  await expect(
    main(page).getByRole("button", { name: "Key actions" }),
  ).toHaveCount(0);
  await expect(
    main(page).getByText("This connection is read-only"),
  ).toBeVisible();
  await snap(page, "read-only keys");
});

test("redis: a 10k-key database pages, filters and sizes its big keys", async ({
  page,
}) => {
  test.slow();
  redisCli(
    bigDb,
    "FLUSHDB",
    "EVAL \"for i=1,10000 do redis.call('SET','bulk:'..i,string.rep('x',(i%50)+1)) end return 1\" 0",
    "EVAL \"for i=1,2000 do redis.call('RPUSH','huge:list',string.rep('y',100)) end return 1\" 0",
  );
  const started = Date.now();
  await openDb(page, bigDb);
  // SCAN's COUNT is a hint: a page holds whole batches, so it can run a few
  // keys past the 200 asked for, depending on the hash table's layout.
  const shown = main(page).getByText(/Showing \d+ keys \(\+more\)/);
  await expect(shown).toBeVisible({ timeout: 20_000 });
  const firstPage = Date.now() - started;
  const count = Number((await shown.textContent())?.match(/\d+/)?.[0]);
  expect(count).toBeGreaterThanOrEqual(200);
  expect(count).toBeLessThan(1000);
  const stop = await startPerf(page);
  await main(page)
    .getByRole("textbox", { name: "Filter keys" })
    .fill("bulk:9999");
  const exact = main(page).getByRole("button", { name: "Open key bulk:9999" });
  await exact.click({ timeout: 5_000 }).catch(() => {});
  await expect(
    main(page).getByText("bulk:9999", { exact: true }).last(),
  ).toBeVisible();
  const perf = await stop();

  await main(page).getByRole("tab", { name: "Memory" }).click();
  await expect(main(page).getByText("huge:list").first()).toBeVisible({
    timeout: 20_000,
  });
  await snap(page, "memory analysis");
  test.info().annotations.push({
    type: "perf",
    description: JSON.stringify({ firstPage, ...perf }),
  });
  expect(firstPage).toBeLessThan(10_000);
});
