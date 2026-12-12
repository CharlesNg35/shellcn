import { execFileSync } from "node:child_process";
import type { Page } from "@playwright/test";
import { createLiveConnection } from "../connections";
import { targetContainer } from "../docker";
import { openConnection } from "../fixtures";
import { expect, expectPaintedCanvas, main, test } from "../smoke";
import {
  canvasHash,
  clickRemote,
  expectTargetFile,
  onTarget,
  openClipboard,
  openDisplay,
  shot,
  targetUp,
  toolbar,
  typeThroughToolbar,
  viewport,
} from "./desktop";

test.use({ video: "on" });

async function connectVNC(page: Page, label: string) {
  const conn = await createLiveConnection(page, "vnc");
  await openConnection(page, conn.name);
  await shot(page, `vnc-${label}-connecting`);
  await expectPaintedCanvas(page);
  await expect(toolbar(page).getByTestId("desktop-readout")).toContainText(
    "1280×800",
  );
  return conn;
}

test("vnc: toolbar keys, clipboard both ways, view-only, scaling and keyboard escape", async ({
  page,
}) => {
  test.setTimeout(180_000);
  execFileSync("docker", ["restart", "-t", "1", targetContainer("vnc")], {
    timeout: 60_000,
  });
  await expect
    .poll(() => targetUp("vnc", 5900), { timeout: 30_000 })
    .toBe("up");
  await connectVNC(page, "dark");
  await shot(page, "vnc-dark-connected");

  await clickRemote(page, 300, 200);
  await typeThroughToolbar(page, "echo typed-ok > /tmp/live-typed\n");
  await expectTargetFile("vnc", "/tmp/live-typed", "typed-ok");

  const panel = await openClipboard(page);
  await panel
    .getByRole("textbox", { name: "Send text" })
    .fill("from-browser-clip");
  await panel.getByRole("button", { name: "Send to remote clipboard" }).click();
  await expect(panel.getByRole("status")).toContainText("Sent");
  await page.keyboard.press("Escape");
  await typeThroughToolbar(page, "echo '");
  await clickRemote(page, 300, 200, "middle");
  await typeThroughToolbar(page, "' > /tmp/live-clip\n");
  await expectTargetFile("vnc", "/tmp/live-clip", "from-browser-clip");

  await typeThroughToolbar(page, "clear; echo remote-clip-ok\n");
  await page.waitForTimeout(500);
  await clickRemote(page, 80, 68, "left", 3);
  const remote = (await openClipboard(page)).getByTestId("remote-clipboard");
  await expect(remote).toContainText("remote-clip-ok", { timeout: 15_000 });
  await shot(page, "vnc-clipboard-popover");
  await page.keyboard.press("Escape");

  const viewOnly = toolbar(page).getByRole("button", { name: "View only" });
  await viewOnly.click();
  await expect(viewOnly).toHaveAttribute("aria-pressed", "true");
  await expect(toolbar(page).getByRole("status")).toHaveText("View only");
  await clickRemote(page, 300, 200);
  await page.keyboard.type("echo vo > /tmp/live-vo\n");
  await shot(page, "vnc-view-only");
  await page.waitForTimeout(1500);
  expect(
    onTarget("vnc", "test -e /tmp/live-vo && echo present || echo absent"),
  ).toBe("absent");
  await viewOnly.click();
  await expect(viewOnly).toHaveAttribute("aria-pressed", "false");

  await typeThroughToolbar(page, "clear; seq 400\n");
  await page.waitForTimeout(800);
  const before = await canvasHash(page);
  const box = await viewport(page).boundingBox();
  await page.mouse.move(box!.x + box!.width * 0.25, box!.y + box!.height * 0.3);
  await page.mouse.wheel(0, -1200);
  await expect
    .poll(() => canvasHash(page), { message: "wheel scrolls the remote xterm" })
    .not.toBe(before);

  await toolbar(page)
    .getByRole("button", { name: "Send special keys" })
    .click();
  await expect(
    page.getByRole("menuitem", { name: "Ctrl+Alt+Del" }),
  ).toBeVisible();
  await shot(page, "vnc-keys-menu");
  await page.getByRole("menuitem", { name: "Ctrl+Alt+Del" }).click();

  const display = await openDisplay(page);
  await shot(page, "vnc-display-settings");
  await display.getByRole("button", { name: "Actual size" }).click();
  await page.keyboard.press("Escape");
  await shot(page, "vnc-scale-actual");
  const actual = await viewport(page).locator("canvas").first().boundingBox();
  expect(Math.round(actual!.width)).toBe(1280);
  const settings = await openDisplay(page);
  await settings.getByRole("button", { name: "Fit to panel" }).click();
  await settings.getByRole("combobox", { name: "Picture quality" }).click();
  await settings.getByRole("option", { name: "Low bandwidth" }).click();
  await expect(
    settings.getByRole("combobox", { name: "Picture quality" }),
  ).toContainText("Low bandwidth");
  await shot(page, "vnc-display-low-quality");
  await toolbar(page).getByRole("button", { name: "Display settings" }).click();
  await expect(settings).toBeHidden();
  await expectPaintedCanvas(page);
  await shot(page, "vnc-scale-fit-low-quality");

  await viewport(page).focus();
  await page.keyboard.press("Control+Alt+Shift");
  await expect
    .poll(() =>
      toolbar(page).evaluate((el) => el.contains(document.activeElement)),
    )
    .toBe(true);
  await shot(page, "vnc-escape-chord-focus");

  await toolbar(page).getByRole("button", { name: "Keyboard help" }).click();
  await expect(page.getByText("give focus back to this page")).toBeVisible();
  await shot(page, "vnc-keyboard-help");
  await page.keyboard.press("Escape");

  await toolbar(page).getByRole("button", { name: "Full screen" }).click();
  await expect
    .poll(() => page.evaluate(() => !!document.fullscreenElement))
    .toBe(true);
  await expect
    .poll(
      async () =>
        (await viewport(page).locator("canvas").first().boundingBox())
          ?.height ?? 0,
      {
        message: "desktop rescales to the full screen",
      },
    )
    .toBeGreaterThan(650);
  await shot(page, "vnc-fullscreen");
  await toolbar(page).getByRole("button", { name: "Exit full screen" }).click();
  await expect
    .poll(() => page.evaluate(() => !!document.fullscreenElement))
    .toBe(false);
});

test("vnc: light theme and narrow window keep the toolbar usable", async ({
  page,
}) => {
  await page.goto("/");
  await page.evaluate(() => localStorage.setItem("shellcn.theme", "light"));
  await connectVNC(page, "light");
  await shot(page, "vnc-light-connected");
  await page.setViewportSize({ width: 820, height: 700 });
  await expectPaintedCanvas(page);
  await expect(
    toolbar(page).getByRole("button", { name: "Send special keys" }),
  ).toBeVisible();
  await expect(
    toolbar(page).getByRole("button", { name: "Full screen" }),
  ).toBeInViewport();
  await shot(page, "vnc-light-narrow");
  await page.evaluate(() => localStorage.removeItem("shellcn.theme"));
});

test("vnc: a restarted target shows the loss and reconnects", async ({
  page,
  issues,
}) => {
  test.setTimeout(180_000);
  issues.allow(/WebSocket|ERR_|Failed to load resource/);
  await connectVNC(page, "restart");
  execFileSync("docker", ["restart", "-t", "1", targetContainer("vnc")], {
    timeout: 60_000,
  });
  await expect(main(page).getByRole("alert").first()).toBeVisible({
    timeout: 30_000,
  });
  await shot(page, "vnc-target-lost");
  await expect
    .poll(() => targetUp("vnc", 5900), { timeout: 30_000 })
    .toBe("up");
  await main(page)
    .getByRole("button", { name: /Reconnect/ })
    .first()
    .click();
  await expectPaintedCanvas(page);
  await shot(page, "vnc-reconnected");
});
