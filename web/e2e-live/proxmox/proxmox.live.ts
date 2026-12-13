import type { Page } from "@playwright/test";
import { snapAtWidths, snapOverlay } from "../snap";
import { expandTree, expect, grid, main, openTreeItem, test } from "../smoke";

const WIDTHS = [1440, 1024] as const;

function row(page: Page, text: string | RegExp) {
  return grid(page).getByRole("row").filter({ hasText: text }).first();
}

async function openGuest(page: Page, name: string): Promise<void> {
  await expandTree(page, ["Nodes"]);
  await openTreeItem(page, "pve");
  await expect(row(page, name)).toBeVisible({ timeout: 20_000 });
  await row(page, name).click();
}

async function tab(page: Page, name: string): Promise<void> {
  await main(page).getByRole("tab", { name, exact: true }).click();
}

// Records the sample timestamps the browser receives on sockets opened after
// arm(), i.e. the panel under test, not the overview's own metrics stream.
function sampleTimes(page: Page): { seen: number[]; arm: () => void } {
  const seen: number[] = [];
  let armed = false;
  page.on("websocket", (ws) => {
    if (!armed) return;
    ws.on("framereceived", ({ payload }) => {
      const text = typeof payload === "string" ? payload : payload.toString();
      for (const m of text.matchAll(/\\?"ts\\?":(\d{13})/g))
        seen.push(Number(m[1]));
    });
  });
  return { seen, arm: () => (armed = true) };
}

async function snapDialogAtWidths(page: Page, name: string): Promise<void> {
  const original = page.viewportSize();
  for (const width of WIDTHS) {
    await page.setViewportSize({ width, height: 900 });
    await snapOverlay(page, `${name}-${width}`);
  }
  if (original) await page.setViewportSize(original);
}

test.describe("proxmox (fake PVE API)", () => {
  test("guest metrics open with the last hour, then live points append", async ({
    page,
    connectLive,
  }) => {
    const { seen: times, arm } = sampleTimes(page);
    await connectLive("proxmox");
    await openGuest(page, "web");
    const opened = Date.now();
    arm();
    await tab(page, "Metrics");
    const panel = main(page);
    await expect(panel.locator("canvas").first()).toBeVisible({
      timeout: 20_000,
    });
    // The first second of the stream already spans the last hour.
    await expect
      .poll(() => times.length, { timeout: 5_000 })
      .toBeGreaterThan(60);
    expect(Math.min(...times)).toBeLessThan(opened - 55 * 60_000);
    await panel
      .locator('[data-test="metrics-range"]')
      .getByText("1h", { exact: true })
      .click();
    const historyCount = times.length;
    await expect
      .poll(() => times.length, { timeout: 15_000 })
      .toBeGreaterThan(historyCount + 1);
    for (let i = 1; i < times.length; i++) {
      expect(times[i], `sample ${i} after sample ${i - 1}`).toBeGreaterThan(
        times[i - 1]!,
      );
    }
    expect(times[times.length - 1]).toBeGreaterThan(opened);
    await snapAtWidths(page, "guest-metrics-1h");
  });

  test("snapshot rollback asks for the snapshot's name", async ({
    page,
    connectLive,
  }) => {
    await connectLive("proxmox");
    await openGuest(page, "web");
    await tab(page, "Snapshots");
    await expect(row(page, "pre-upgrade")).toBeVisible({ timeout: 20_000 });
    await expect(
      grid(page).getByRole("row").filter({ hasText: "current" }),
    ).toHaveCount(0);
    await row(page, "pre-upgrade").click({ button: "right" });
    await page.getByRole("menuitem", { name: "Roll back" }).click();

    const dialog = page.getByRole("dialog");
    await expect(dialog).toContainText("Roll back to snapshot pre-upgrade?");
    await expect(dialog.locator("label strong")).toHaveText("pre-upgrade");
    const go = dialog.getByRole("button", { name: /Roll back/ });
    await expect(go).toBeDisabled();
    await dialog.getByRole("textbox").fill("pre-upgrad");
    await expect(go).toBeDisabled();
    await snapDialogAtWidths(page, "snapshot-rollback-confirm");
    await dialog.getByRole("button", { name: "Cancel" }).click();
    await expect(dialog).toBeHidden();
  });

  test("node power asks for the node's name", async ({ page, connectLive }) => {
    await connectLive("proxmox");
    await openTreeItem(page, "Nodes");
    await expect(row(page, "pve")).toBeVisible({ timeout: 20_000 });
    await row(page, "pve").click();
    await main(page)
      .getByRole("button", { name: "Power", exact: true })
      .click();

    const dialog = page.getByRole("dialog");
    await expect(dialog).toContainText("Reboot or shut down node pve?");
    await expect(dialog).toContainText("Running guests are affected.");
    await expect(dialog.locator("label strong")).toHaveText("pve");
    const go = dialog.getByRole("button", { name: "Power", exact: true });
    await expect(go).toBeDisabled();
    await dialog.getByRole("textbox").last().fill("pve2");
    await expect(go).toBeDisabled();
    await snapDialogAtWidths(page, "node-power-confirm");
    await dialog.getByRole("button", { name: "Cancel" }).click();
    await expect(dialog).toBeHidden();
  });
});
