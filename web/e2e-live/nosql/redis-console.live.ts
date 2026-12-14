import type { Page } from "@playwright/test";
import { createLiveConnection } from "../connections";
import { live } from "../env";
import { snap, snapOverlay } from "../snap";
import {
  createConnection,
  expect,
  openConnection,
  test,
  uniqueName,
} from "../fixtures";
import {
  closeFind,
  pasteIntoTerminal,
  pasteTextIntoTerminal,
  terminal,
  terminalOutputHold,
  waitConnected,
} from "../terminal-helpers";

let name = "";
const writable = uniqueName("live-redis-writable");

test.beforeAll(async ({ browser }) => {
  const page = await browser.newPage();
  ({ name } = await createLiveConnection(page, "redis"));
  await createConnection(page, "Redis", writable, {
    host: live.targets.redis.host,
    port: live.targets.redis.port,
    read_only: { toggle: false },
  });
  await page.close();
});

async function matchCount(page: Page, text: string): Promise<number> {
  const find = page.getByRole("textbox", {
    name: "Find in terminal",
    exact: true,
  });
  if (!(await find.isVisible().catch(() => false))) {
    await page.getByRole("button", { name: "Search terminal" }).click();
  }
  await find.fill(text);
  const count = page.locator('[data-test="terminal-search-count"]');
  await expect(count).toHaveText(/ of \d+$|No results/);
  const match = /of (\d+)$/.exec((await count.textContent()) ?? "");
  return match ? Number(match[1]) : 0;
}

async function openConsole(page: Page, connection = name): Promise<void> {
  await openConnection(page, connection);
  await page.getByRole("tab", { name: "Console" }).click();
  await waitConnected(page);
  await terminal(page).click();
}

test("edits lines with arrows, history and multibyte backspace", async ({
  page,
}) => {
  await openConsole(page);
  await page.keyboard.type("ECHO left-ok");
  await page.keyboard.press("ArrowLeft");
  await page.keyboard.press("ArrowLeft");
  await page.keyboard.type("X");
  await page.keyboard.press("Enter");
  await expect.poll(() => matchCount(page, "left-Xok")).toBe(2);
  await closeFind(page);

  await terminal(page).click();
  await page.keyboard.press("ArrowUp");
  await page.keyboard.press("Enter");
  await expect.poll(() => matchCount(page, "left-Xok")).toBe(4);
  await closeFind(page);

  await terminal(page).click();
  await page.keyboard.type("ECHO bé");
  await page.keyboard.press("Backspace");
  await page.keyboard.type("x漢🚀");
  await page.keyboard.press("Enter");
  await expect.poll(() => matchCount(page, "bx漢🚀")).toBe(2);
  expect(await matchCount(page, "[A")).toBe(0);
});

test("cancels the line on Ctrl+C like a shell and keeps the console open", async ({
  page,
}) => {
  await openConsole(page);
  await page.keyboard.type("ECHO never-run");
  await page.keyboard.press("Control+C");
  await page.keyboard.type("ECHO after-interrupt");
  await page.keyboard.press("Enter");
  await expect.poll(() => matchCount(page, "after-interrupt")).toBe(2);
  // The cancelled line stays visible with ^C and was never sent.
  expect(await matchCount(page, "never-run^C")).toBe(1);
  expect(await matchCount(page, "never-run")).toBe(1);
  await expect(page.locator('[data-test="terminal-status"]')).toHaveText(
    "Connected",
  );
});

test("takes a paste larger than the input backlog", async ({ page }) => {
  test.setTimeout(240_000);
  const output = await terminalOutputHold(page);
  await openConsole(page);

  // With output held, the console stalls mid-reply, so nothing reads the
  // paste and it overfills the server's input queue; the session must slow
  // down, not end.
  output.hold();
  await page.keyboard.type("HGETALL big:hash");
  await page.keyboard.press("Enter");
  await pasteIntoTerminal(page, 5 << 20);
  await page.keyboard.press("Control+C");
  await page.waitForTimeout(3_000);
  output.release();

  // The cancel and this command queue behind the whole paste.
  await page.keyboard.type("ECHO alive-after-paste");
  await page.keyboard.press("Enter");
  await expect
    .poll(() => matchCount(page, "alive-after-paste"), { timeout: 180_000 })
    .toBe(2);
  await expect(page.locator('[data-test="terminal-status"]')).toHaveText(
    "Connected",
  );
});

test("stays responsive when typing and resizing while output is paused", async ({
  page,
}) => {
  test.setTimeout(120_000);
  const output = await terminalOutputHold(page);
  await openConsole(page);
  output.forwarded.length = 0;

  // With output held, the console's echo of the first key blocks on the paused
  // bridge, so its line editor stays locked while more keys and a resize keep
  // arriving. A resize that waited on that lock used to stop the frame reader,
  // so the resume below was never read and the console wedged for good.
  output.hold();
  await page.keyboard.type("HGETALL big:hash");
  await page.keyboard.press("Enter");
  await page.keyboard.type("ab");
  await page.keyboard.press("Control+C");
  await page.setViewportSize({ width: 1300, height: 860 });
  // The resize is debounced in the page; it must reach the server while held.
  await expect
    .poll(() => output.forwarded.some((frame) => frame.includes('"resize"')))
    .toBe(true);
  output.release();

  await terminal(page).click();
  await page.keyboard.type("ECHO alive-after-flood");
  await page.keyboard.press("Enter");
  await expect
    .poll(() => matchCount(page, "alive-after-flood"), { timeout: 60_000 })
    .toBe(2);
  await expect(page.locator('[data-test="terminal-status"]')).toHaveText(
    "Connected",
  );
});

test("completes commands on Tab, explains them and prints replies like redis-cli", async ({
  page,
}) => {
  await openConsole(page);
  await page.keyboard.type("hgeta");
  await page.keyboard.press("Tab");
  // The unique completion prints the command's syntax from COMMAND DOCS.
  await expect.poll(() => matchCount(page, "HGETALL key")).toBeGreaterThan(0);
  await closeFind(page);
  await terminal(page).click();
  await page.keyboard.type("session:1");
  await page.keyboard.press("Enter");
  await expect.poll(() => matchCount(page, '"agent" => "live-seed"')).toBe(1);
  await closeFind(page);

  await terminal(page).click();
  await page.keyboard.type("HELP set");
  await page.keyboard.press("Enter");
  await expect.poll(() => matchCount(page, "SET key value")).toBeGreaterThan(0);
  await closeFind(page);

  await terminal(page).click();
  await snap(page, "redis-console-help-and-replies");
  await terminal(page).click();
  await page.keyboard.type("SET console:blocked 1");
  await page.keyboard.press("Enter");
  await expect
    .poll(() => matchCount(page, "read-only mode blocks SET"))
    .toBe(1);
});

test("read-only refuses a script that writes and runs the read-only script variant", async ({
  page,
}) => {
  await openConsole(page);
  await page.keyboard.type(
    `EVAL "return redis.call('SET','console:eval','x')" 0`,
  );
  await page.keyboard.press("Enter");
  await expect
    .poll(() => matchCount(page, "read-only mode blocks EVAL"))
    .toBe(1);
  await closeFind(page);

  await terminal(page).click();
  await page.keyboard.type(
    `EVAL_RO "return redis.call('GET','user:1:name')" 0`,
  );
  await page.keyboard.press("Enter");
  await expect.poll(() => matchCount(page, '"User 1"')).toBe(1);
  await closeFind(page);

  await terminal(page).click();
  await page.keyboard.type("EXISTS console:eval");
  await page.keyboard.press("Enter");
  await expect.poll(() => matchCount(page, "(integer) 0")).toBe(1);
});

function confirmDialog(page: Page, command: string) {
  return page.getByRole("dialog", { name: `Run ${command}?` });
}

// Cancels the confirmation dialogs a pasted script opens, one per held
// command, until none is left. Cancelling one opens the next in its place, so
// every click targets the dialog showing one specific command: if that dialog
// has already been replaced, the click finds nothing and the loop moves on to
// the one now showing.
async function cancelDialogs(page: Page): Promise<number> {
  const dialog = page.getByRole("dialog");
  let cancelled = 0;
  while (
    await dialog
      .first()
      .waitFor({ state: "visible", timeout: 1500 })
      .then(() => true)
      .catch(() => false)
  ) {
    const command = (
      await dialog.first().getByRole("listitem").first().innerText()
    ).trim();
    const showing = dialog.filter({
      has: page.getByRole("listitem").filter({
        hasText: new RegExp(`^\\s*${escapeRegExp(command)}\\s*$`),
      }),
    });
    const clicked = await showing
      .getByRole("button", { name: "Cancel" })
      .click({ timeout: 2000 })
      .then(() => true)
      .catch(() => false);
    await expect(showing).toHaveCount(0);
    if (clicked) cancelled++;
  }
  return cancelled;
}

function escapeRegExp(s: string): string {
  return s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

test("a paste never answers the console's confirmation dialog", async ({
  page,
}) => {
  await openConsole(page, writable);
  await pasteTextIntoTerminal(page, "SET console:pasted 1\ny\n");
  const set = confirmDialog(page, "SET");
  await expect(set).toBeVisible();
  await expect(set).toContainText("SET console:pasted 1");
  await set.getByRole("button", { name: "Cancel" }).click();
  await cancelDialogs(page);
  await expect.poll(() => matchCount(page, "Cancelled.")).toBeGreaterThan(0);
  await closeFind(page);

  await terminal(page).click();
  await pasteTextIntoTerminal(
    page,
    "CONFIG SET maxmemory-samples 7\nCONFIG SET\n",
  );
  const config = confirmDialog(page, "CONFIG SET");
  await expect(config).toBeVisible();
  await expect(
    config.getByRole("button", { name: "Run CONFIG SET" }),
  ).toBeDisabled();
  await cancelDialogs(page);

  await terminal(page).click();
  await page.keyboard.type("EXISTS console:pasted");
  await page.keyboard.press("Enter");
  await page.keyboard.type("CONFIG GET maxmemory-samples");
  await page.keyboard.press("Enter");
  await expect.poll(() => matchCount(page, "(integer) 0")).toBe(1);
  await expect.poll(() => matchCount(page, '"5"')).toBe(1);
});

test("asks before writes and makes dangerous commands typed-confirm by name", async ({
  page,
}) => {
  await openConsole(page, writable);
  await page.keyboard.type("SET console:confirmed yes-value");
  await page.keyboard.press("Enter");
  const set = confirmDialog(page, "SET");
  await expect(set).toBeVisible();
  await snapOverlay(page, "redis-console-confirm-dialog");
  await set.getByRole("button", { name: "Run SET" }).click();
  await expect(set).toBeHidden();
  await terminal(page).click();
  await page.keyboard.type("GET console:confirmed");
  await page.keyboard.press("Enter");
  await expect.poll(() => matchCount(page, '"yes-value"')).toBe(1);
  await closeFind(page);

  await terminal(page).click();
  await page.keyboard.type("FLUSHDB");
  await page.keyboard.press("Enter");
  const flush = confirmDialog(page, "FLUSHDB");
  await expect(flush).toBeVisible();
  const run = flush.getByRole("button", { name: "Run FLUSHDB" });
  await expect(run).toBeDisabled();
  await flush.getByRole("textbox").fill("flushdb");
  await expect(run).toBeDisabled();
  await flush.getByRole("textbox").fill("FLUSHDB");
  await expect(run).toBeEnabled();
  await snapOverlay(page, "redis-console-typed-confirmation");
  await flush.getByRole("button", { name: "Cancel" }).click();
  await expect(flush).toBeHidden();
  await expect.poll(() => matchCount(page, "Cancelled.")).toBe(1);
  await closeFind(page);

  await terminal(page).click();
  await page.keyboard.type("DEL console:confirmed");
  await page.keyboard.press("Enter");
  const del = confirmDialog(page, "DEL");
  await del.getByRole("button", { name: "Run DEL" }).click();
  await expect.poll(() => matchCount(page, "(integer) 1")).toBe(1);
});

test("a write in the console refreshes the key tree it left open, a read does not", async ({
  page,
}) => {
  const key = uniqueName("console:changed");
  let listings = 0;
  page.on("request", (r) => {
    if (r.url().includes("redis.keys.list")) listings++;
  });
  const keysTab = page.getByRole("tab", { name: "Keys" });
  const consoleTab = page.getByRole("tab", { name: "Console" });
  await openConnection(page, writable);
  await keysTab.click();
  await expect(
    page.getByRole("button", { name: "Refresh keys" }),
  ).toBeEnabled();
  await page.waitForLoadState("networkidle");

  await consoleTab.click();
  await waitConnected(page);
  await terminal(page).click();
  let before = listings;
  await page.keyboard.type(`EXISTS ${key}`);
  await page.keyboard.press("Enter");
  await expect.poll(() => matchCount(page, "(integer) 0")).toBeGreaterThan(0);
  await closeFind(page);
  await keysTab.click();
  await page.waitForTimeout(1000);
  expect(listings, "a read leaves the tree alone").toBe(before);

  await consoleTab.click();
  await terminal(page).click();
  before = listings;
  await page.keyboard.type(`SET ${key} v`);
  await page.keyboard.press("Enter");
  await confirmDialog(page, "SET")
    .getByRole("button", { name: "Run SET" })
    .click();
  await expect.poll(() => matchCount(page, "OK")).toBeGreaterThan(0);
  await closeFind(page);
  await keysTab.click();
  await expect
    .poll(() => listings, { message: "the tree reloads its keys" })
    .toBeGreaterThan(before);
  await snap(page, "redis-keys-after-console-write");

  await consoleTab.click();
  await terminal(page).click();
  await page.keyboard.type(`DEL ${key}`);
  await page.keyboard.press("Enter");
  await confirmDialog(page, "DEL")
    .getByRole("button", { name: "Run DEL" })
    .click();
  await expect.poll(() => matchCount(page, "(integer) 1")).toBeGreaterThan(0);
});
