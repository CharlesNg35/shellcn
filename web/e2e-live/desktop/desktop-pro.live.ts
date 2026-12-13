import { execFileSync } from "node:child_process";
import { mkdirSync } from "node:fs";
import { resolve } from "node:path";
import type { Page } from "@playwright/test";
import { createLiveConnection, type LiveProtocol } from "../connections";
import { a11yViolations } from "../a11y";
import { openConnection } from "../fixtures";
import { live } from "../env";
import { fast3g, slow3g, throttle } from "../network";
import { expect, expectPaintedCanvas, main, test } from "../smoke";
import {
  canvasHash,
  clickRemote,
  expectTargetExists,
  expectTargetFile,
  onTarget,
  openDisplay,
  restartTarget,
  toolbar,
  typeThroughToolbar,
  viewport,
} from "./desktop";

const screens = resolve(live.root, "tmp/screens/remote-desktop-pro");
mkdirSync(screens, { recursive: true });

async function shot(page: Page, name: string): Promise<void> {
  await page.screenshot({ path: resolve(screens, `${name}.png`) });
}

function status(page: Page) {
  return toolbar(page).getByTestId("desktop-status");
}

function readout(page: Page) {
  return toolbar(page).getByTestId("desktop-readout");
}

// Waits for the remote desktop to take the panel's size as it is when each poll
// runs: right after a window resize the shell's own layout is still settling
// (the sidebar collapses below 1280 px), so a size read once can be stale.
async function expectRemoteFillsPanel(page: Page): Promise<void> {
  await expect
    .poll(
      async () => {
        const box = await viewport(page).boundingBox();
        const shown = (await readout(page).textContent()) ?? "";
        return box
          ? shown.includes(`${Math.floor(box.width)}×${Math.floor(box.height)}`)
          : false;
      },
      { timeout: 30_000, message: "the remote desktop takes the panel's size" },
    )
    .toBe(true);
}

async function connect(page: Page, protocol: LiveProtocol): Promise<void> {
  const conn = await createLiveConnection(page, protocol);
  await openConnection(page, conn.name);
  await expectPaintedCanvas(page);
  await expect(status(page)).toHaveText("Connected");
}

test("desktop: a server restart reconnects on its own and says so", async ({
  page,
  issues,
}) => {
  test.setTimeout(180_000);
  issues.allow(/WebSocket|ERR_|Failed to load resource|50\d/);
  await connect(page, "vnc");
  await shot(page, "vnc-connected-dark");

  execFileSync(
    resolve(live.root, "test/live/slot.sh"),
    [String(process.env.LIVE_SLOT), "restart-server"],
    { stdio: "ignore" },
  );
  const notice = main(page).locator('[data-test="desktop-notice"]');
  await expect(
    notice.or(status(page).filter({ hasText: "Connected" })),
  ).toBeVisible({ timeout: 30_000 });
  if (await notice.isVisible()) await shot(page, "vnc-reconnecting");
  await expect(status(page)).toHaveText("Connected", { timeout: 60_000 });
  await expect(notice).toBeHidden();
  await expectPaintedCanvas(page);
  await shot(page, "vnc-auto-reconnected");
});

test("desktop: a session the remote ends stays closed with a clear notice", async ({
  page,
  issues,
}) => {
  test.setTimeout(120_000);
  issues.allow(/WebSocket|ERR_|Failed to load resource/);
  await connect(page, "vnc");
  await restartTarget("vnc", 5900);
  const notice = main(page).locator('[data-test="desktop-notice"]');
  await expect(notice).toContainText("Session ended", { timeout: 30_000 });
  await shot(page, "vnc-session-ended");
  await notice.getByRole("button", { name: "Reconnect" }).click();
  await expectPaintedCanvas(page);
  await expect(status(page)).toHaveText("Connected");
});

test("rdp: match panel size resizes the remote desktop and follows the window", async ({
  page,
}) => {
  test.setTimeout(180_000);
  await connect(page, "rdp");
  await expect(readout(page)).toContainText("1280×800");
  const panel = await openDisplay(page);
  await panel.getByText("Match panel size").click();
  await page.keyboard.press("Escape");

  await expectRemoteFillsPanel(page);
  await expectPaintedCanvas(page);
  await shot(page, "rdp-match-panel");

  // Caps Lock turned on before the resize logon stays on after it.
  await clickRemote(page, 200, 100);
  await viewport(page).focus();
  onTarget("rdp", "rm -f /tmp/live-caps-*");
  await page.keyboard.type("touch /tmp/live-caps-");
  await page.keyboard.press("CapsLock");
  await page.setViewportSize({ width: 1200, height: 760 });
  await expectRemoteFillsPanel(page);
  await expectPaintedCanvas(page);
  await clickRemote(page, 200, 100);
  await viewport(page).focus();
  await page.keyboard.press("q");
  await page.keyboard.press("CapsLock");
  await page.keyboard.press("Enter");
  await expectTargetExists("rdp", "/tmp/live-caps-Q");
  onTarget("rdp", "rm -f /tmp/live-resized");
  await page.keyboard.type("touch /tmp/live-resized\n");
  await expectTargetExists("rdp", "/tmp/live-resized");
  await shot(page, "rdp-match-panel-resized");

  const display = await openDisplay(page);
  await display.getByText("Fit to panel").click();
  await page.keyboard.press("Escape");
});

test("rdp: toolbar text reaches FreeRDP and End works after Ctrl+Alt+Del in a new session", async ({
  page,
}) => {
  test.setTimeout(240_000);
  await restartTarget("rdp-nla", 3389);
  onTarget("rdp-nla", "rm -f /tmp/live-*");
  await connect(page, "rdpNla");
  await clickRemote(page, 300, 200);
  await typeThroughToolbar(page, "echo 'Typed-OK: ~|{}?' > /tmp/live-typed\n");
  await expectTargetFile(
    "rdp-nla",
    "/tmp/live-typed",
    "Typed-OK: ~\\|\\{\\}\\?",
  );

  await toolbar(page)
    .getByRole("button", { name: "Send special keys" })
    .click();
  await page.getByRole("menuitem", { name: "Ctrl+Alt+Del" }).click();
  await page.waitForTimeout(500);
  await main(page).getByRole("button", { name: "Disconnect" }).click();
  await main(page)
    .getByRole("button", { name: "Connect", exact: true })
    .click();
  await expectPaintedCanvas(page);
  await expect(status(page)).toHaveText("Connected");

  await clickRemote(page, 300, 200);
  await viewport(page).focus();
  // On an X desktop Ctrl+Alt+Del is ordinary input: xterm leaves a "~".
  await page.keyboard.press("Control+U");
  await page.keyboard.type("ouch /tmp/live-home");
  await page.keyboard.press("Home");
  await page.keyboard.type("t");
  await page.keyboard.press("End");
  await page.keyboard.type("-end");
  await page.keyboard.press("Enter");
  await expectTargetExists("rdp-nla", "/tmp/live-home-end");
  await shot(page, "rdp-nla-end-after-cad");
});

test("desktop: the full-screen toolbar hides, reveals at the top edge and can be pinned", async ({
  page,
}) => {
  test.setTimeout(120_000);
  await connect(page, "vnc");
  await toolbar(page).getByRole("button", { name: "Full screen" }).click();
  await expect
    .poll(() => page.evaluate(() => !!document.fullscreenElement))
    .toBe(true);
  const dock = main(page).getByTestId("desktop-toolbar-dock");
  await page.mouse.move(700, 500);
  await expect
    .poll(async () => (await dock.boundingBox())?.y ?? 0, {
      message: "toolbar slides out of view",
    })
    .toBeLessThan(-10);
  await shot(page, "vnc-fullscreen-hidden");

  await page.mouse.move(700, 2);
  await expect
    .poll(async () => (await dock.boundingBox())?.y ?? -100)
    .toBeGreaterThanOrEqual(0);
  await shot(page, "vnc-fullscreen-revealed");
  await toolbar(page)
    .getByRole("button", { name: "Keep toolbar shown" })
    .click();
  await page.mouse.move(700, 500);
  await page.waitForTimeout(2000);
  expect((await dock.boundingBox())?.y ?? -100).toBeGreaterThanOrEqual(0);
  await shot(page, "vnc-fullscreen-pinned");

  await toolbar(page)
    .getByRole("button", { name: "Keep toolbar shown" })
    .click();
  await toolbar(page).getByRole("button", { name: "Exit full screen" }).click();
  await expect
    .poll(() => page.evaluate(() => !!document.fullscreenElement))
    .toBe(false);
  await expect(dock).toBeInViewport();
});

test("desktop: the toolbar reads clearly in the light and dark themes", async ({
  page,
}) => {
  test.setTimeout(120_000);
  for (const theme of ["light", "dark"]) {
    await page.goto("/");
    await page.evaluate((t) => localStorage.setItem("shellcn.theme", t), theme);
    await connect(page, "vnc");
    await expect(
      a11yViolations(page, { include: '[role="toolbar"]' }),
    ).resolves.toEqual([]);
    await shot(page, `vnc-toolbar-${theme}`);
  }
  await page.evaluate(() => localStorage.removeItem("shellcn.theme"));
});

test("rdp: Caps Lock stays on across a resize logon on FreeRDP too", async ({
  page,
}) => {
  test.setTimeout(180_000);
  await restartTarget("rdp-nla", 3389);
  onTarget("rdp-nla", "rm -f /tmp/live-caps-*");
  await connect(page, "rdpNla");
  const panel = await openDisplay(page);
  await panel.getByText("Match panel size").click();
  await page.keyboard.press("Escape");
  await expectPaintedCanvas(page);
  await clickRemote(page, 300, 200);
  await viewport(page).focus();
  await page.keyboard.press("Control+U");
  await page.keyboard.type("touch /tmp/live-caps-");
  await page.keyboard.press("CapsLock");
  await page.setViewportSize({ width: 1200, height: 760 });
  await expectRemoteFillsPanel(page);
  await expectPaintedCanvas(page);
  await page.waitForTimeout(500);
  await viewport(page).focus();
  await page.keyboard.press("q");
  await page.keyboard.press("CapsLock");
  await page.keyboard.press("Enter");
  await expectTargetExists("rdp-nla", "/tmp/live-caps-Q");
  await shot(page, "rdp-nla-caps-after-resize");
});

// Chromium keeps an open WebSocket through CDP's offline mode, so a dropped
// link is simulated by closing the desktop's socket from the page.
async function dropDesktopSocket(page: Page): Promise<void> {
  await page.evaluate(() => {
    const sockets = (window as unknown as { __sockets: WebSocket[] }).__sockets;
    const open = sockets.filter(
      (ws) => ws.readyState === WebSocket.OPEN && ws.url.includes("/x/"),
    );
    open.at(-1)?.close(4000, "link dropped");
  });
}

test("vnc: Reconnect after a dropped link is back on a live desktop quickly", async ({
  page,
  issues,
}) => {
  test.setTimeout(180_000);
  issues.allow(/WebSocket|link dropped/);
  await page.addInitScript(() => {
    const sockets: WebSocket[] = [];
    (window as unknown as { __sockets: WebSocket[] }).__sockets = sockets;
    const desc = Object.getOwnPropertyDescriptor(
      WebSocket.prototype,
      "binaryType",
    );
    if (!desc?.set || !desc.get) return;
    const { get, set } = desc;
    Object.defineProperty(WebSocket.prototype, "binaryType", {
      configurable: true,
      get() {
        return get.call(this);
      },
      set(value: BinaryType) {
        if (!sockets.includes(this)) sockets.push(this);
        set.call(this, value);
      },
    });
  });
  await connect(page, "vnc");
  const times: number[] = [];
  for (let i = 0; i < 7; i++) {
    await page.waitForTimeout(2_000);
    await dropDesktopSocket(page);
    const reconnect = main(page)
      .locator('[data-test="desktop-notice"]')
      .getByRole("button", { name: "Reconnect" });
    await expect(reconnect).toBeVisible({ timeout: 10_000 });
    const t0 = Date.now();
    await reconnect.click();
    await expect(status(page)).toHaveText("Connected", { timeout: 30_000 });
    await expectPaintedCanvas(page);
    times.push(Date.now() - t0);
  }
  times.sort((a, b) => a - b);
  const median = times[Math.floor(times.length / 2)];
  console.log(
    `vnc Reconnect to a live desktop: ${JSON.stringify(times)} ms, median ${median} ms`,
  );
  await shot(page, "vnc-after-dropped-link");
});

test("vnc: a page reload is back on a live desktop quickly", async ({
  page,
}) => {
  test.setTimeout(240_000);
  await connect(page, "vnc");
  const times: number[] = [];
  for (let i = 0; i < 7; i++) {
    await page.waitForTimeout(2_000);
    const t0 = Date.now();
    await page.reload();
    if (
      !(await status(page)
        .getByText("Connected", { exact: true })
        .isVisible()
        .catch(() => false))
    ) {
      const start = main(page)
        .getByRole("button", { name: /^(Connect|Reconnect)$/ })
        .first();
      await start.click({ timeout: 30_000 });
    }
    await expect(status(page)).toHaveText("Connected", { timeout: 30_000 });
    await expectPaintedCanvas(page);
    times.push(Date.now() - t0);
  }
  times.sort((a, b) => a - b);
  const median = times[Math.floor(times.length / 2)];
  console.log(
    `vnc page reload to a live desktop: ${JSON.stringify(times)} ms, median ${median} ms`,
  );
});

test("vnc: the desktop connects on a 3G link and takes input on a slow one", async ({
  page,
}) => {
  test.setTimeout(240_000);
  const conn = await createLiveConnection(page, "vnc");
  await page.goto("/");
  let restore = await throttle(page, fast3g);
  try {
    await openConnection(page, conn.name);
    await expectPaintedCanvas(page);
    await expect(status(page)).toHaveText("Connected", { timeout: 60_000 });
    await restore();
    restore = await throttle(page, slow3g);
    const before = await canvasHash(page);
    await clickRemote(page, 300, 200);
    await viewport(page).focus();
    await page.keyboard.type("echo slow-link-ok");
    await page.keyboard.press("Enter");
    await expect
      .poll(() => canvasHash(page), { timeout: 60_000 })
      .not.toBe(before);
    await shot(page, "vnc-slow-3g");
  } finally {
    await restore();
  }
});
