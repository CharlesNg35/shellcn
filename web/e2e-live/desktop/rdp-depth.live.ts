import type { Page } from "@playwright/test";
import { createLiveConnection } from "../connections";
import { openConnection, selectConnection } from "../fixtures";
import { expect, expectPaintedCanvas, main, test } from "../smoke";
import {
  clickRemote,
  expectTargetFile,
  onTarget,
  openClipboard,
  openDisplay,
  restartTarget,
  shot,
  toolbar,
  typeThroughToolbar,
  viewport,
} from "./desktop";

test.use({ video: "on" });

const unicode = "Grüße € 中文 ✓";

test("rdp: clipboard both ways with Unicode text", async ({ page }) => {
  test.setTimeout(180_000);
  await restartTarget("rdp", 3389);
  const conn = await createLiveConnection(page, "rdp");
  await openConnection(page, conn.name);
  await expectPaintedCanvas(page);
  await clickRemote(page, 300, 200);

  const panel = await openClipboard(page);
  await panel.getByRole("textbox", { name: "Send text" }).fill(unicode);
  await panel.getByRole("button", { name: "Send to remote clipboard" }).click();
  await expect(panel.getByRole("status")).toContainText("Sent");
  await page.keyboard.press("Escape");
  await typeThroughToolbar(
    page,
    "xclip -selection clipboard -o > /tmp/live-rdp-clip\n",
  );
  await expectTargetFile("rdp", "/tmp/live-rdp-clip", unicode);

  await typeThroughToolbar(
    page,
    "printf 'r\\303\\251mote \\342\\202\\254 copy' | xclip -selection clipboard\n",
  );
  const remote = (await openClipboard(page)).getByTestId("remote-clipboard");
  await expect(remote).toContainText("rémote € copy", { timeout: 15_000 });
  await settled(page);
  await shot(page, "rdp-clipboard-unicode");
  await page.keyboard.press("Escape");
});

test("rdp: connection speed and keyboard layout reach the server", async ({
  page,
}) => {
  test.setTimeout(120_000);
  await restartTarget("rdp", 3389);
  const conn = await createLiveConnection(page, "rdpTuned");
  await selectConnection(page, conn.name);
  await page
    .getByRole("button", { name: "Edit connection", exact: true })
    .first()
    .click();
  const dialog = page.getByRole("dialog", { name: /Edit connection/i });
  const program = dialog.locator('[data-field-path="start_program"]');
  await program.scrollIntoViewIfNeeded();
  await expect(
    dialog.locator('[data-field-path="connection_speed"]'),
  ).toContainText("Low bandwidth");
  await expect(
    dialog.locator('[data-field-path="keyboard_layout"]'),
  ).toContainText("French");
  await shot(page, "rdp-connection-settings");
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await openConnection(page, conn.name);
  await expectPaintedCanvas(page);
  await shot(page, "rdp-low-bandwidth-french");
  const log = onTarget(
    "rdp",
    "grep -ihE 'keylayout|keyboard layout|km-' /var/log/xrdp.log 2>/dev/null | tail -3",
  );
  console.log(`xrdp keyboard log:\n${log}`);
  expect(log).toMatch(/0x0000040c|km-0000040c/i);
});

test("rdp: a start program runs instead of the desktop shell", async ({
  page,
}) => {
  test.setTimeout(120_000);
  await restartTarget("rdp", 3389);
  onTarget("rdp", "rm -f /tmp/live-start-program");
  const conn = await createLiveConnection(page, "rdpStartProgram");
  await openConnection(page, conn.name);
  await expect
    .poll(
      () =>
        onTarget(
          "rdp",
          "test -e /tmp/live-start-program && echo ran || echo no",
        ),
      {
        timeout: 20_000,
      },
    )
    .toBe("ran");
  expect(
    onTarget("rdp", "pgrep -x twm >/dev/null && echo twm || echo none"),
  ).toBe("none");
  await expect(main(page).locator("canvas")).toBeVisible();
  await shot(page, "rdp-start-program");
  await expect
    .poll(async () => (await page.request.get("/api/audit/me")).text(), {
      message: "the logon's audit row names the start program",
    })
    .toContain("/usr/local/bin/live-start-program");
});

// In Fit, the canvas is the remote desktop scaled to the largest size the
// panel holds, centred.
async function expectFitsPanel(page: Page, label: string): Promise<void> {
  await animationsDone(page);
  const canvas = viewport(page).locator("canvas").first();
  await expect
    .poll(
      async () => {
        const panel = await viewport(page).boundingBox();
        const box = await canvas.boundingBox();
        if (!panel || !box) return "not laid out";
        const scale = Math.min(panel.width / 1280, panel.height / 800);
        const w = 1280 * scale;
        const h = 800 * scale;
        const cx = panel.x + panel.width / 2 - (box.x + box.width / 2);
        const cy = panel.y + panel.height / 2 - (box.y + box.height / 2);
        const ok =
          Math.abs(box.width - w) <= 2 &&
          Math.abs(box.height - h) <= 2 &&
          Math.abs(cx) <= 2 &&
          Math.abs(cy) <= 2;
        return ok
          ? "fits"
          : `canvas ${Math.round(box.width)}x${Math.round(box.height)} off-centre ${Math.round(cx)},${Math.round(cy)}; want ${Math.round(w)}x${Math.round(h)} in ${Math.round(panel.width)}x${Math.round(panel.height)}`;
      },
      { timeout: 10_000, message: `Fit at ${label}` },
    )
    .toBe("fits");
}

async function animationsDone(page: Page): Promise<void> {
  await page.evaluate(() =>
    Promise.allSettled(document.getAnimations().map((a) => a.finished)),
  );
}

// Waits for popover and hint transitions so a screenshot shows the settled UI.
async function settled(page: Page): Promise<void> {
  await expect(page.getByTestId("desktop-capture-hint")).toHaveCount(0);
  await animationsDone(page);
}

async function pickDisplay(
  page: Page,
  scale: string,
  quality: string,
): Promise<void> {
  const display = await openDisplay(page);
  await display.getByRole("button", { name: scale }).click();
  await display.getByRole("combobox", { name: "Picture quality" }).click();
  await display.getByRole("option", { name: quality }).click();
  await toolbar(page).getByRole("button", { name: "Display settings" }).click();
  await expect(display).toBeHidden();
}

test("desktop: scaling and quality are remembered per connection", async ({
  page,
}) => {
  test.setTimeout(150_000);
  await restartTarget("rdp", 3389);
  const slow = await createLiveConnection(page, "rdp");
  await openConnection(page, slow.name);
  await expectPaintedCanvas(page);
  await pickDisplay(page, "Actual size", "Low bandwidth");

  const lan = await createLiveConnection(page, "vnc");
  await openConnection(page, lan.name);
  await expectPaintedCanvas(page);
  await pickDisplay(page, "Fit to panel", "High quality");

  await openConnection(page, slow.name);
  await expectPaintedCanvas(page);
  const display = await openDisplay(page);
  await expect(
    display.getByRole("combobox", { name: "Picture quality" }),
  ).toContainText("Low bandwidth");
  await expect(
    display.getByRole("button", { name: "Actual size" }),
  ).toHaveAttribute("aria-pressed", "true");
  await settled(page);
  await shot(page, "display-settings-remembered");
});

for (const theme of ["dark", "light"] as const) {
  test(`desktop: display popover reads clearly in ${theme} at 1440 and 1024`, async ({
    page,
  }) => {
    test.setTimeout(120_000);
    await page.goto("/");
    await page.evaluate((t) => localStorage.setItem("shellcn.theme", t), theme);
    const conn = await createLiveConnection(page, "rdp");
    await openConnection(page, conn.name);
    await expectPaintedCanvas(page);
    await clickRemote(page, 300, 200);
    for (const width of [1440, 1024]) {
      await page.setViewportSize({ width, height: 900 });
      const display = await openDisplay(page);
      await settled(page);
      for (const name of ["Fit to panel", "Actual size", "Match panel size"]) {
        const segment = display.getByRole("button", { name });
        const box = await segment.boundingBox();
        expect(box!.height, `${name} stays on one line`).toBeLessThan(40);
      }
      const opacity = await display.evaluate(
        (el) =>
          getComputedStyle(el.closest("[data-pc-name=popover]") ?? el).opacity,
      );
      expect(opacity).toBe("1");
      await shot(page, `display-popover-${theme}-${width}`);
      await toolbar(page)
        .getByRole("button", { name: "Display settings" })
        .click();
      await expect(display).toBeHidden();
      await expectFitsPanel(page, `${width}`);
    }
    await page.setViewportSize({ width: 1440, height: 900 });
    await expectFitsPanel(page, "1440 again");
    const sidebar = page.getByRole("button", { name: "Collapse sidebar" });
    await sidebar.click();
    await expectFitsPanel(page, "1440 with the sidebar collapsed");
    const frame = await viewport(page)
      .locator("canvas")
      .first()
      .evaluate((el) => getComputedStyle(el).boxShadow);
    expect(frame, "the remote screen has a visible edge").toContain(
      "rgb(51, 65, 85)",
    );
    const letterbox = await viewport(page).evaluate((el) => {
      for (let n: Element | null = el; n; n = n.parentElement) {
        const bg = getComputedStyle(n).backgroundColor;
        if (bg !== "rgba(0, 0, 0, 0)") return bg;
      }
      return "none";
    });
    expect(letterbox).toBe("rgb(2, 6, 23)");
    await shot(page, `display-fit-${theme}-sidebar-collapsed`);
    await viewport(page).focus();
    const actual = await openDisplay(page);
    await actual.getByRole("button", { name: "Actual size" }).click();
    await toolbar(page)
      .getByRole("button", { name: "Display settings" })
      .click();
    await expect(actual).toBeHidden();
    await page.setViewportSize({ width: 1024, height: 700 });
    await settled(page);
    await shot(page, `display-actual-${theme}-1024`);
    await page.setViewportSize({ width: 1440, height: 900 });
    const fit = await openDisplay(page);
    await fit.getByRole("button", { name: "Fit to panel" }).click();
    await toolbar(page)
      .getByRole("button", { name: "Display settings" })
      .click();
    await expect(fit).toBeHidden();
    await page.getByRole("button", { name: "Expand sidebar" }).click();
    await expectFitsPanel(page, "1440 with the sidebar expanded");
    await page.evaluate(() => localStorage.removeItem("shellcn.theme"));
  });
}
