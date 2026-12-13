import type { Page } from "@playwright/test";
import { createLiveConnection } from "../connections";
import { live } from "../env";
import { snap } from "../snap";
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

test("a paste never answers the console's own confirmation", async ({
  page,
}) => {
  await openConsole(page, writable);
  await pasteTextIntoTerminal(page, "SET console:pasted 1\ny\n");
  await expect.poll(() => matchCount(page, "Run it? [y/N]")).toBe(1);
  await closeFind(page);
  await terminal(page).click();
  await page.keyboard.press("Enter");
  await expect.poll(() => matchCount(page, "Cancelled.")).toBe(1);
  await closeFind(page);

  await terminal(page).click();
  await pasteTextIntoTerminal(
    page,
    "CONFIG SET maxmemory-samples 7\nCONFIG SET\n",
  );
  await expect
    .poll(() => matchCount(page, "Type CONFIG SET to run it"))
    .toBe(1);
  await closeFind(page);
  await terminal(page).click();
  await page.keyboard.press("Enter");
  await expect.poll(() => matchCount(page, "Cancelled.")).toBe(2);
  await closeFind(page);

  await terminal(page).click();
  await page.keyboard.type("SET console:pasted 2");
  await page.keyboard.press("Enter");
  await expect.poll(() => matchCount(page, "Run it? [y/N]")).toBe(2);
  await closeFind(page);
  await terminal(page).click();
  await pasteTextIntoTerminal(page, "y");
  await page.keyboard.press("Enter");
  await expect
    .poll(() => matchCount(page, "A pasted answer does not confirm"))
    .toBe(1);
  await closeFind(page);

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
  await expect.poll(() => matchCount(page, "Run it? [y/N]")).toBe(1);
  await closeFind(page);
  await terminal(page).click();
  await page.keyboard.type("y");
  await page.keyboard.press("Enter");
  await page.keyboard.type("GET console:confirmed");
  await page.keyboard.press("Enter");
  await expect.poll(() => matchCount(page, '"yes-value"')).toBe(1);
  await closeFind(page);

  await terminal(page).click();
  await page.keyboard.type("FLUSHDB");
  await page.keyboard.press("Enter");
  await expect.poll(() => matchCount(page, "Type FLUSHDB to run it")).toBe(1);
  await closeFind(page);
  // A click drops the search match selection, so the shot shows the prompt.
  await terminal(page).click();
  await snap(page, "redis-console-typed-confirmation");
  await terminal(page).click();
  await page.keyboard.type("y");
  await page.keyboard.press("Enter");
  await expect.poll(() => matchCount(page, "Cancelled.")).toBe(1);
  await closeFind(page);

  await terminal(page).click();
  await page.keyboard.type("DEL console:confirmed");
  await page.keyboard.press("Enter");
  // The answer counts only once the question is on screen, never typed ahead.
  await expect.poll(() => matchCount(page, "Run it? [y/N]")).toBe(2);
  await closeFind(page);
  await terminal(page).click();
  await page.keyboard.type("y");
  await page.keyboard.press("Enter");
  await expect.poll(() => matchCount(page, "(integer) 1")).toBe(1);
});
