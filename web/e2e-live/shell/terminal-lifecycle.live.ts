import { execFileSync } from "node:child_process";
import { resolve } from "node:path";
import type { Page } from "@playwright/test";
import { live } from "../env";
import { measureHeap, megabytes } from "../heap";
import { probeServer } from "../server";
import { createLiveConnection } from "../connections";
import { expect, openConnection, test } from "../fixtures";
import {
  expectShellPrints,
  typeInTerminal,
  waitConnected,
} from "../terminal-helpers";

let name = "";

test.beforeAll(async ({ browser }) => {
  const page = await browser.newPage();
  ({ name } = await createLiveConnection(page, "ssh"));
  await page.close();
});

async function metric(metricName: string): Promise<number> {
  return (await probeServer()).metrics[metricName] ?? Number.NaN;
}

async function settle(
  page: Page,
  read: () => Promise<number>,
  ok: (v: number) => boolean,
): Promise<number> {
  let value = await read();
  for (let i = 0; i < 40 && !ok(value); i++) {
    await page.waitForTimeout(250);
    value = await read();
  }
  return value;
}

test("open/close cycles release browser memory and server goroutines", async ({
  page,
}) => {
  test.setTimeout(240_000);
  await openConnection(page, name);
  await waitConnected(page);
  const main = page.getByRole("main");
  const cycle = async () => {
    await main.getByRole("button", { name: "Disconnect" }).click();
    await expect(
      page.getByRole("application", { name: "Terminal session" }),
    ).toBeHidden();
    await main.getByRole("button", { name: "Connect", exact: true }).click();
    await waitConnected(page);
  };

  for (let i = 0; i < 3; i++) await cycle();
  await main.getByRole("button", { name: "Disconnect" }).click();
  const baselineGoroutines = await settle(
    page,
    () => metric("go_goroutines"),
    () => false,
  );
  await main.getByRole("button", { name: "Connect", exact: true }).click();
  await waitConnected(page);

  const samples: number[] = [];
  for (let i = 0; i < 30; i++) {
    await cycle();
    if (i % 5 === 4) samples.push((await measureHeap(page)).usedBytes);
  }
  console.log("heap MB per 5 cycles:", samples.map(megabytes).join(", "));
  // A leaked terminal costs about 0.5 MB a cycle. What still creeps up is V8's
  // compiled code and Chrome's performance-timeline entries, so the heap may
  // rise a little in every batch; the bound is on the total.
  const growth = samples.at(-1)! - samples[0];
  expect(growth, "heap growth over 25 cycles").toBeLessThan(2 * 1048576);

  await main.getByRole("button", { name: "Disconnect" }).click();
  const ws = await settle(
    page,
    () => metric("shellcn_ws_connections"),
    (v) => v === 0,
  );
  expect(ws, "server websockets after disconnect").toBe(0);
  const goroutines = await settle(
    page,
    () => metric("go_goroutines"),
    (v) => v <= baselineGoroutines + 3,
  );
  console.log("goroutines baseline/after:", baselineGoroutines, goroutines);
  expect(goroutines).toBeLessThanOrEqual(baselineGoroutines + 3);
});

test("reconnects on its own after the server restarts", async ({
  page,
  issues,
}) => {
  test.setTimeout(120_000);
  // Retries that land while the server is still coming up are refused; the
  // browser logs each one, and riding them out is what is under test.
  issues.allow(
    /Error during WebSocket handshake: Unexpected response code: 50[23]/,
  );
  await openConnection(page, name);
  await waitConnected(page);
  await typeInTerminal(page, "echo before-restart-$((6*7))");
  await expectShellPrints(page, "before-restart-42");

  execFileSync(
    resolve(live.root, "test/live/slot.sh"),
    [String(live.slot), "restart-server"],
    {
      stdio: "ignore",
    },
  );

  await expect(page.locator('[data-test="terminal-status"]')).not.toHaveText(
    "Connected",
  );
  await waitConnected(page);
  await typeInTerminal(page, "echo after-restart-$((6*8))");
  await expectShellPrints(page, "after-restart-48");
  // Scrollback from before the drop is kept.
  await expectShellPrints(page, "before-restart-42");
});
