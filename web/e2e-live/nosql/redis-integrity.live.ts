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

// The seeded keyspace lives in database 0; these keys get their own database
// so a filter finds them in one scan and cleanup cannot touch the seed.
const db = 7;
const connection = uniqueName("live-redis-rw");

// Commands go through redis-cli's stdin so quoted "\xff" escapes reach Redis
// as raw bytes.
function redisCli(...commands: string[]): string {
  return docker(
    "exec",
    "-i",
    targetContainer("redis"),
    "sh",
    "-c",
    `printf '%s\\n' "$@" | redis-cli -n ${db}`,
    "redis-cli",
    ...commands,
  );
}

const main = (page: Page) => page.getByRole("main");

async function openKey(page: Page, key: string): Promise<void> {
  await openConnection(page, connection);
  await main(page).getByRole("combobox", { name: "Database" }).click();
  await page
    .getByRole("option", { name: new RegExp(`^Database ${db}\\b`) })
    .click();
  await main(page).getByRole("tab", { name: "Keys" }).click();
  await main(page).getByRole("textbox", { name: "Filter keys" }).fill(key);
  await main(page).getByTitle(key, { exact: true }).click();
  await expect(main(page).getByText(key, { exact: true }).last()).toBeVisible();
}

async function replaceValue(page: Page, text: string): Promise<void> {
  await main(page).locator(".cm-content").last().click();
  await page.keyboard.press("ControlOrMeta+a");
  await page.keyboard.insertText(text);
}

test.beforeAll(async ({ browser }) => {
  const fields = Array.from({ length: 600 }, (_, i) => `f${i} v`).join(" ");
  redisCli(
    "FLUSHDB",
    `HSET live:big ${fields}`,
    'SET "live: padded " spaced',
    "SET live:padded plain",
    'SET live:bin "\\xff\\x00AB"',
    'SET "live:\\xffkey" v',
    "HSET live:ttl a 1",
    "PEXPIRE live:ttl 600000",
  );
  const page = await browser.newPage();
  await createConnection(page, "Redis", connection, {
    host: live.targets.redis.host,
    port: live.targets.redis.port,
    read_only: { toggle: false },
  });
  await page.close();
});

test.afterAll(() => {
  redisCli("FLUSHDB");
});

test("a hash larger than the read limit opens read-only", async ({ page }) => {
  await openKey(page, "live:big");
  await expect(
    main(page).getByText(/Showing the first 500 of 600 items/),
  ).toBeVisible();
  await expect(main(page).getByRole("button", { name: "Save" })).toHaveCount(0);
});

test("a key with surrounding spaces is read and deleted as itself", async ({
  page,
}) => {
  await openKey(page, "live: padded ");
  await expect(main(page).locator(".cm-content").last()).toHaveText("spaced");

  await main(page).getByRole("button", { name: "Delete", exact: true }).click();
  const confirm = page.getByRole("alertdialog", { name: "Delete key?" });
  await expect(confirm).toContainText('Delete "live: padded "?');
  await confirm.getByRole("button", { name: "Delete" }).click();
  await expect(page.getByText("Key deleted")).toBeVisible();

  expect(redisCli('EXISTS "live: padded "')).toBe("0");
  expect(redisCli("GET live:padded")).toBe("plain");
});

test("binary values show as hex and binary keys stay addressable", async ({
  page,
}) => {
  await openKey(page, "live:bin");
  await expect(main(page).getByText(/binary data/)).toBeVisible();
  await expect(main(page).locator(".cm-content").last()).toContainText(
    "ff 00 41 42",
  );

  await main(page).getByRole("textbox", { name: "Filter keys" }).fill("key");
  await main(page).getByTitle("live:\\xffkey", { exact: true }).click();
  await expect(main(page).locator(".cm-content").last()).toHaveText("v");
});

test("an invalid edit is refused and a valid one keeps the key's TTL", async ({
  page,
}) => {
  await openKey(page, "live:ttl");
  await expect(main(page).locator(".cm-content").last()).toContainText(
    /"a":\s*"1"/,
  );
  await replaceValue(page, '{"a": "2",}');
  await main(page).getByRole("button", { name: "Save" }).click();
  await expect(main(page).getByText(/not valid JSON/)).toBeVisible();
  expect(redisCli("HGET live:ttl a")).toBe("1");

  await replaceValue(page, '{"a": "2", "b": "3"}');
  await main(page).getByRole("button", { name: "Save" }).click();
  await expect(page.getByText("Key saved")).toBeVisible();
  expect(redisCli("HGET live:ttl b")).toBe("3");
  // Set to 600 s in beforeAll; losing it would read -1.
  expect(Number(redisCli("PTTL live:ttl"))).toBeGreaterThan(500_000);
  await expect(
    main(page).getByText("live:ttl", { exact: true }).last(),
  ).toBeVisible();
});
