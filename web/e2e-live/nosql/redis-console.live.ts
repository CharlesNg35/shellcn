import type { Page } from "@playwright/test";
import { createLiveConnection } from "../connections";
import { expect, openConnection, test } from "../fixtures";
import {
  closeFind,
  pasteIntoTerminal,
  terminal,
  terminalOutputHold,
  waitConnected,
} from "../terminal-helpers";

let name = "";

test.beforeAll(async ({ browser }) => {
  const page = await browser.newPage();
  ({ name } = await createLiveConnection(page, "redis"));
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

async function openConsole(page: Page): Promise<void> {
  await openConnection(page, name);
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

test("stays responsive when typing during a reply that pauses output", async ({
  page,
}) => {
  test.setTimeout(120_000);
  const control: string[] = [];
  page.on("websocket", (ws) =>
    ws.on("framesent", ({ payload }) => {
      const text = String(payload);
      if (text.startsWith("\0")) control.push(JSON.parse(text.slice(1)).type);
    }),
  );
  await openConsole(page);

  // The seeded 20,000-field hash replies with about 800 KiB; a throttled client
  // falls behind and the panel pauses output.
  const cdp = await page.context().newCDPSession(page);
  await cdp.send("Emulation.setCPUThrottlingRate", { rate: 20 });
  await page.keyboard.type("HGETALL big:hash");
  await page.keyboard.press("Enter");
  await expect
    .poll(() => control.includes("pause"), { timeout: 30_000 })
    .toBe(true);
  // Keystrokes and a resize while paused used to wedge the console for good.
  await page.keyboard.type("ab");
  await page.keyboard.press("Control+C");
  await page.setViewportSize({ width: 1300, height: 860 });
  await cdp.send("Emulation.setCPUThrottlingRate", { rate: 1 });

  await expect
    .poll(() => control.includes("resume"), { timeout: 30_000 })
    .toBe(true);
  await terminal(page).click();
  await page.keyboard.type("ECHO alive-after-flood");
  await page.keyboard.press("Enter");
  await expect
    .poll(() => matchCount(page, "alive-after-flood"), { timeout: 30_000 })
    .toBe(2);
  await expect(page.locator('[data-test="terminal-status"]')).toHaveText(
    "Connected",
  );
});
