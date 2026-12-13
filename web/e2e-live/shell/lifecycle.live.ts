import type { Page } from "@playwright/test";
import { createLiveConnection } from "../connections";
import { expect, test } from "../fixtures";
import {
  newPids,
  openWorkspace,
  serverStats,
  sshSessionPids,
  trackWebSockets,
} from "../lifecycle-helpers";

let sshA = "";
let sshB = "";

test.beforeAll(async ({ browser }) => {
  const page = await browser.newPage();
  sshA = (await createLiveConnection(page, "ssh")).name;
  sshB = (await createLiveConnection(page, "ssh")).name;
  await page.close();
});

async function typeInTerminal(page: Page, line: string): Promise<void> {
  await page
    .getByRole("main")
    .getByRole("application", { name: "Terminal session" })
    .click();
  await page.keyboard.type(line);
  await page.keyboard.press("Enter");
}

async function terminalFind(page: Page, text: string): Promise<void> {
  const find = page.getByRole("textbox", { name: "Find in terminal" });
  if (!(await find.isVisible().catch(() => false))) {
    await page.getByRole("button", { name: "Search terminal" }).click();
  }
  await find.fill(text);
  await expect(
    page.getByRole("status").filter({ hasText: /^[1-9]\d* of \d+$/ }),
  ).toBeVisible();
}

test("disconnecting live terminals ends their SSH sessions and returns sockets to baseline", async ({
  page,
  request,
}) => {
  const sockets = trackWebSockets(page);
  await page.goto("/");
  const baseline = {
    server: await serverStats(request),
    ssh: sshSessionPids(),
  };

  for (const name of [sshA, sshB]) {
    await openWorkspace(page, name);
    await expect(
      page.getByRole("main").getByRole("application", {
        name: "Terminal session",
      }),
    ).toBeVisible();
  }
  await expect.poll(() => sockets.live(), { timeout: 20_000 }).toBe(2);
  // Our sessions are the sshd processes that appeared after the baseline;
  // sessions left by earlier runs may still be winding down, so they are
  // tracked by PID rather than by count.
  let ours: number[] = [];
  await expect
    .poll(
      () => {
        ours = newPids(sshSessionPids(), baseline.ssh);
        return ours.length;
      },
      { timeout: 20_000 },
    )
    .toBeGreaterThanOrEqual(2);

  for (const name of [sshA, sshB]) {
    await openWorkspace(page, name);
    await page
      .getByRole("main")
      .getByRole("button", { name: "Disconnect" })
      .click();
  }

  await expect.poll(() => sockets.live(), { timeout: 20_000 }).toBe(0);
  await expect
    .poll(
      () => {
        const alive = sshSessionPids();
        return ours.filter((pid) => alive.has(pid));
      },
      { timeout: 20_000 },
    )
    .toEqual([]);
  await expect
    .poll(async () => (await serverStats(request)).goroutines, {
      timeout: 30_000,
    })
    .toBeLessThanOrEqual(baseline.server.goroutines + 10);
});

test("switching between open tabs keeps the terminal session without reconnecting", async ({
  page,
}) => {
  const sockets = trackWebSockets(page);
  await page.goto("/");
  await openWorkspace(page, sshA);
  await typeInTerminal(page, "echo $$ > /tmp/lifecycle-shell-pid");

  await page.getByRole("main").getByRole("tab", { name: "Snippets" }).click();
  await openWorkspace(page, sshB);
  await openWorkspace(page, sshA);
  await page.getByRole("main").getByRole("tab", { name: "Terminal" }).click();

  await typeInTerminal(
    page,
    '[ "$$" = "$(cat /tmp/lifecycle-shell-pid)" ] && echo same-shell-$((6*7))',
  );
  await terminalFind(page, "same-shell-42");
  // One shell for each connection; coming back to the first opens none.
  expect(sockets.opened(/ssh\.shell/)).toBe(2);
});
