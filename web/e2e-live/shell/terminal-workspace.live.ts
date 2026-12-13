import type { Page } from "@playwright/test";
import { createLiveConnection } from "../connections";
import { expect, openConnection, test, uniqueName } from "../fixtures";
import { measureHeap, megabytes } from "../heap";
import { snap, snapCurrent } from "../snap";
import {
  allConnected,
  broadcastLine,
  buildGrid,
  focusPane,
  panes,
  reset,
  split,
} from "../terminal-grid-helpers";
import {
  checkPaneSizes,
  domNodes,
  installGridProbe,
  openSockets,
  serverGauges,
} from "../terminal-grid-probe";

let name = "";

test.beforeAll(async ({ browser }) => {
  const page = await browser.newPage();
  ({ name } = await createLiveConnection(page, "ssh"));
  await page.close();
});

// Retries the search: a flooded pane may still be draining its backlog.
async function paneFinds(
  page: Page,
  index: number,
  text: string,
  timeout = 10_000,
) {
  const pane = panes(page).nth(index);
  const find = pane.getByRole("textbox", {
    name: "Find in terminal",
    exact: true,
  });
  await pane.getByRole("button", { name: "Search terminal" }).click();
  await expect(async () => {
    await find.fill("");
    await find.fill(text);
    await expect(
      pane.locator('[data-test="terminal-search-count"]'),
    ).toHaveText(/^[1-9]\d* of \d+$/, { timeout: 1_000 });
  }).toPass({ timeout });
  await pane.getByRole("button", { name: "Close search" }).click();
}

test("a 16-pane grid survives a flood and window resizes with every shell sized to its pane", async ({
  page,
}) => {
  test.setTimeout(300_000);
  await installGridProbe(page);
  await openConnection(page, name);
  await allConnected(page, 1);

  // Past OpenSSH's 10 sessions per connection, panes ride extra connections.
  await buildGrid(page, 4);
  await allConnected(page, 16);
  expect(await openSockets(page)).toBe(16);
  await snap(page, "grid-16");

  await focusPane(page, 0);
  await page.keyboard.press("Control+Shift+B");
  const banner = page.locator('[data-test="terminal-broadcast-banner"]');
  await expect(banner).toContainText("Broadcasting to 16 panes");
  await snap(page, "broadcast-16");
  await banner.getByRole("button", { name: /Stop broadcasting/ }).click();
  await expect(banner).toHaveCount(0);

  // The file browser needs its own SSH session while 16 shells hold the rest.
  await page.getByRole("tab", { name: "Files" }).click();
  await expect(page.getByText("ssh_host_keys", { exact: true })).toBeVisible({
    timeout: 30_000,
  });
  await expect(page.getByText(/open failed/)).toHaveCount(0);
  await page.getByRole("tab", { name: "Terminal" }).click();
  await allConnected(page, 16);

  await broadcastLine(
    page,
    "timeout 3 yes 0123456789abcdefghij0123456789; echo flood-done-$((6*7))",
  );
  for (const index of [0, 7, 15]) {
    await paneFinds(page, index, "flood-done-42", 90_000);
  }

  for (const size of [
    { width: 1280, height: 800 },
    { width: 1680, height: 1050 },
    { width: 1440, height: 900 },
  ]) {
    await page.setViewportSize(size);
    await page.waitForTimeout(400);
  }
  const fits = await checkPaneSizes(page, panes(page), "ws16");
  expect(
    fits.filter((pane) => !pane.fits || pane.pty !== pane.sent),
    "panes whose shell size differs from the pane",
  ).toEqual([]);

  await reset(page);
  await expect.poll(() => openSockets(page)).toBe(1);
  await expect
    .poll(async () => (await serverGauges()).ws, { timeout: 15_000 })
    .toBe(1);
});

test("splitting and closing panes releases terminals, sockets and DOM", async ({
  page,
}) => {
  test.setTimeout(240_000);
  await installGridProbe(page);
  await openConnection(page, name);
  await reset(page);
  await allConnected(page, 1);
  const cycle = async () => {
    await split(page, 0, "D");
    await allConnected(page, 2);
    await focusPane(page, 1);
    await page.keyboard.press("Control+Shift+X");
    await expect(panes(page)).toHaveCount(1);
  };
  for (let i = 0; i < 3; i++) await cycle();
  const heapBefore = (await measureHeap(page)).usedBytes;
  const domBefore = await domNodes(page);
  for (let i = 0; i < 25; i++) await cycle();
  const heapAfter = (await measureHeap(page)).usedBytes;
  console.log(
    `heap ${megabytes(heapBefore)} -> ${megabytes(heapAfter)} MB over 25 cycles`,
  );
  expect(heapAfter - heapBefore, "heap growth over 25 cycles").toBeLessThan(
    2 * 1048576,
  );
  expect(Math.abs((await domNodes(page)) - domBefore)).toBeLessThan(20);
  await expect.poll(() => openSockets(page)).toBe(1);
});

test("terminal tabs keep their shells, and a pane maximizes and moves", async ({
  page,
}) => {
  await installGridProbe(page);
  await openConnection(page, name);
  await reset(page);
  await allConnected(page, 1);
  const tabs = page.getByRole("tablist", { name: "Terminal tabs" });

  await focusPane(page, 0);
  await page.keyboard.type("export TAB_MARK=one");
  await page.keyboard.press("Enter");
  await page.keyboard.press("Control+Shift+Enter");
  await expect(tabs.getByRole("tab")).toHaveCount(2);
  await allConnected(page, 1);
  await snap(page, "two-terminal-tabs");
  // The theme toggle took focus for the second-theme shot.
  await focusPane(page, 0);
  expect(await openSockets(page)).toBe(2);

  await page.keyboard.press("Control+Shift+PageUp");
  await expect(tabs.getByRole("tab").first()).toHaveAttribute(
    "aria-selected",
    "true",
  );
  await focusPane(page, 0);
  await page.keyboard.type('[ "$TAB_MARK" = one ] && echo kept-$((4+4))');
  await page.keyboard.press("Enter");
  await paneFinds(page, 0, "kept-8");

  await tabs
    .getByRole("tab")
    .last()
    .getByRole("button", { name: /^Close / })
    .click();
  await expect(tabs.getByRole("tab")).toHaveCount(1);
  await expect.poll(() => openSockets(page)).toBe(1);

  await split(page, 0, "D");
  await allConnected(page, 2);
  const order = () =>
    panes(page).evaluateAll((els) =>
      els.map((el) => el.getAttribute("data-pane-id")),
    );
  const [left, right] = await order();

  await focusPane(page, 0);
  await page.keyboard.press("Control+Shift+Z");
  await expect(panes(page)).toHaveCount(1);
  await expect(panes(page).first()).toHaveAttribute("data-pane-id", left!);
  const hidden = page.locator('[data-test="terminal-hidden-panes"]');
  await expect(hidden).toHaveText(/\+1 hidden pane$/);
  await snap(page, "maximized-pane");
  await hidden.click();
  await expect(panes(page)).toHaveCount(2);

  const handle = panes(page).first().locator("[data-pane-drag-handle]");
  const target = panes(page).last();
  const box = (await target.boundingBox())!;
  await handle.dragTo(target, {
    targetPosition: { x: box.width - 30, y: box.height / 2 },
  });
  await expect.poll(order).toEqual([right, left]);
  await allConnected(page, 2);
});

test("the snippet palette types a saved snippet into the active pane", async ({
  page,
}) => {
  await openConnection(page, name);
  const main = page.getByRole("main");
  await main.getByRole("tab", { name: "Snippets" }).click();
  await main.getByRole("button", { name: "New snippet" }).click();
  const form = page.getByRole("dialog");
  // Snippets outlive a connection, so each run names its own.
  const snippet = uniqueName("grid-probe");
  await form.getByLabel("Name").fill(snippet);
  await form.getByLabel("Command").fill("echo snippet-$((3*3))");
  await form
    .getByRole("button", { name: /^(Save|Create|New snippet)$/ })
    .click();
  await expect(form).toBeHidden();

  await main.getByRole("tab", { name: "Terminal" }).click();
  await reset(page);
  await allConnected(page, 1);
  await focusPane(page, 0);
  await page.keyboard.press("Control+Shift+G");
  const palette = page.locator('[data-test="snippet-palette"]');
  await expect(palette).toBeVisible();
  await palette.getByRole("textbox").fill(snippet);
  await expect(palette.getByRole("option")).toHaveCount(1);
  await snapCurrent(page, "snippet-palette");
  await palette.getByRole("textbox").focus();
  await page.keyboard.press("Control+Enter");
  await expect(palette).toBeHidden();
  await paneFinds(page, 0, "snippet-9");
});
