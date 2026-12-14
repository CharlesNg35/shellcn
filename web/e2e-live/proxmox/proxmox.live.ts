import type { APIRequestContext, Page } from "@playwright/test";
import { live } from "../env";
import { snap, snapAtWidths, snapOverlay } from "../snap";
import { expandTree, expect, grid, main, openTreeItem, test } from "../smoke";
import {
  expectShellPrints,
  typeInTerminal,
  waitConnected,
} from "../terminal-helpers";

const WIDTHS = [1440, 1024] as const;

function row(page: Page, text: string | RegExp) {
  return grid(page).getByRole("row").filter({ hasText: text }).first();
}

interface FakeCall {
  Method: string;
  Path: string;
  Body: string;
}

// The mutations the fake PVE API received, read from the fake itself.
async function fakeCalls(api: APIRequestContext): Promise<FakeCall[]> {
  const { host, port } = live.targets.pve;
  const res = await api.get(`https://${host}:${port}/_fake/calls`);
  expect(res.ok()).toBe(true);
  return res.json();
}

const ROLLBACK = "/api2/json/nodes/pve/qemu/100/snapshot/pre-upgrade/rollback";
const RESTORE = "/api2/json/nodes/pve/qemu";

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

  test("snapshot rollback asks for the snapshot's name, then rolls back that snapshot", async ({
    page,
    connectLive,
    playwright,
  }) => {
    const api = await playwright.request.newContext({
      ignoreHTTPSErrors: true,
    });
    const rollbacks = async () =>
      (await fakeCalls(api)).filter((c) => c.Path === ROLLBACK);
    const before = (await rollbacks()).length;
    await connectLive("proxmox");
    await openGuest(page, "web");
    await tab(page, "Snapshots");
    await expect(row(page, "pre-upgrade")).toBeVisible({ timeout: 20_000 });
    await expect(
      grid(page).getByRole("row").filter({ hasText: "current" }),
    ).toHaveCount(0);
    const openRollback = async () => {
      await row(page, "pre-upgrade").click({ button: "right" });
      await page.getByRole("menuitem", { name: "Roll back" }).click();
    };
    await openRollback();

    const dialog = page.getByRole("dialog");
    await expect(dialog).toContainText("Roll back to snapshot pre-upgrade?");
    const go = dialog.getByRole("button", { name: /Roll back/ });
    // Choosing it sends the rollback; the gateway holds it and names the
    // phrase it accepts.
    await expect(dialog.locator("label strong")).toHaveText("pre-upgrade");
    await expect(go).toBeDisabled();
    await dialog.getByRole("textbox").fill("pre-upgrad");
    await expect(go).toBeDisabled();
    await snapDialogAtWidths(page, "snapshot-rollback-confirm");
    await dialog.getByRole("button", { name: "Cancel" }).click();
    await expect(dialog).toBeHidden();
    expect(await rollbacks()).toHaveLength(before);

    await openRollback();
    await dialog.getByRole("textbox").fill("pre-upgrade");
    await go.click();
    await expect(dialog).toBeHidden({ timeout: 15_000 });
    await expect.poll(async () => (await rollbacks()).length).toBe(before + 1);
    const call = (await rollbacks()).at(-1)!;
    expect(call.Method).toBe("POST");
    expect(call.Body).toBe("");
    await api.dispose();
  });

  test("restoring over a guest names it and asks for its VMID", async ({
    page,
    connectLive,
    playwright,
  }) => {
    const api = await playwright.request.newContext({
      ignoreHTTPSErrors: true,
    });
    const restores = async () =>
      (await fakeCalls(api)).filter(
        (c) => c.Method === "POST" && c.Path === RESTORE,
      );
    const before = (await restores()).length;
    await connectLive("proxmox");
    await openGuest(page, "web");
    await tab(page, "Backups");
    await expect(row(page, "vzdump-qemu-100")).toBeVisible({ timeout: 20_000 });
    await row(page, "vzdump-qemu-100").click({ button: "right" });
    await page.getByRole("menuitem", { name: "Restore" }).click();

    const dialog = page.getByRole("dialog");
    const vmid = dialog.getByRole("combobox", { name: "Target VMID" });
    const suggestions = page.getByRole("listbox");
    // Escape right after typing, before the suggestions arrive, closes nothing
    // and leaves the list closed.
    await vmid.pressSequentially("1");
    await vmid.press("Escape");
    await page.waitForTimeout(800);
    await expect(suggestions).toBeHidden();
    await expect(dialog).toBeVisible();
    await expect(page.getByText("Discard this action?")).toHaveCount(0);
    await vmid.fill("");
    await vmid.click();
    await vmid.pressSequentially("10");
    await expect(suggestions).toContainText("101 (next free VMID)");
    await vmid.press("Escape");
    await vmid.fill("100");
    await expect(
      page.getByRole("dialog", { name: "Restore VM 100 (web)" }),
    ).toBeVisible();
    await expect(dialog).toContainText(
      "Restore this backup archive into VM 100 (web).",
    );
    await expect(dialog).not.toContainText("disks are replaced");
    await expect(dialog).toContainText(
      "Leave empty to restore each disk to the storage it was backed up from.",
    );
    await dialog.getByText("Overwrite existing guest").click();
    await expect(
      dialog.getByText(
        "VM 100 (web) and its current disks are replaced. This cannot be undone.",
      ),
    ).toBeVisible();
    await expect(dialog).not.toContainText(
      "into VM 100 (web). VM 100 (web) and its",
    );
    const prompt = dialog.locator("label strong");
    await expect(prompt).toHaveText("100");
    const go = dialog.getByRole("button", { name: "Restore", exact: true });
    await expect(go).toBeDisabled();
    await snapDialogAtWidths(page, "restore-awaiting-confirm");

    // The prompt follows the VMID as it is typed, before the field blurs.
    await vmid.click();
    await vmid.press("End");
    await vmid.pressSequentially("0");
    await expect(prompt).toHaveText("1000");
    await expect(vmid).toBeFocused();
    await vmid.press("Backspace");
    await expect(prompt).toHaveText("100");
    await expect(suggestions).toContainText("VM 100 (web)");
    await vmid.press("Escape");
    await expect(suggestions).toBeHidden();
    await expect(dialog).toBeVisible();

    await dialog.getByRole("textbox").last().fill("100");
    await expect(go).toBeEnabled();
    await snapDialogAtWidths(page, "restore-overwrite-confirm");
    await go.click();
    await expect(dialog).toBeHidden({ timeout: 15_000 });
    await expect.poll(async () => (await restores()).length).toBe(before + 1);
    const body = JSON.parse((await restores()).at(-1)!.Body);
    expect(body).toMatchObject({ vmid: "100", force: 1 });
    await api.dispose();
  });

  test("destroy asks for the guest's id and names the guest", async ({
    page,
    connectLive,
  }) => {
    await connectLive("proxmox");
    await openGuest(page, "ct1");
    await main(page)
      .getByRole("button", { name: "Destroy", exact: true })
      .click();

    const dialog = page.getByRole("dialog");
    await expect(dialog.locator("label strong")).toHaveText("200");
    await expect(dialog.locator('p[id$="-context"]')).toContainText(
      /node\s*pve.*vmid\s*200 \(ct1\)/,
    );
    const go = dialog.getByRole("button", { name: "Destroy" });
    await dialog.getByRole("textbox").last().fill("ct1");
    await expect(go).toBeDisabled();
    await snapDialogAtWidths(page, "guest-destroy-confirm");
    await dialog.getByRole("button", { name: "Cancel" }).click();
    await expect(dialog).toBeHidden();
    await expect(
      main(page).getByRole("button", { name: "Destroy", exact: true }),
    ).toBeVisible();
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
    const go = dialog.getByRole("button", { name: "Power", exact: true });
    await dialog.getByRole("combobox").click();
    await page.getByRole("option", { name: "Reboot" }).click();
    // Submitting sends the call; the gateway holds it and names the phrase.
    await go.click();
    await expect(dialog.locator("label strong")).toHaveText("pve");
    await expect(go).toBeDisabled();
    await dialog.getByRole("textbox").last().fill("pve2");
    await expect(go).toBeDisabled();
    await snapDialogAtWidths(page, "node-power-confirm");
    await dialog.getByRole("button", { name: "Cancel" }).click();
    await expect(dialog).toBeHidden();
  });

  test("the node Shell tab runs commands over termproxy, sized as the terminal", async ({
    page,
    connectLive,
  }) => {
    let size = "";
    page.on("websocket", (ws) =>
      ws.on("framesent", ({ payload }) => {
        if (typeof payload !== "string" || !payload.startsWith("\0")) return;
        try {
          const c = JSON.parse(payload.slice(1));
          if (c.type === "resize") size = `${c.rows} ${c.cols}`;
        } catch {
          /* not a control frame */
        }
      }),
    );
    await connectLive("proxmox");
    await openTreeItem(page, "Nodes");
    await expect(row(page, "pve")).toBeVisible({ timeout: 20_000 });
    await row(page, "pve").click();
    await tab(page, "Shell");
    await waitConnected(page);

    await typeInTerminal(page, "pveversion");
    await expectShellPrints(page, "pve-manager/8.1.0/fake");

    // stty prints rows then columns; it matches only if termproxy got them in its order.
    await expect.poll(() => size).not.toBe("");
    await typeInTerminal(page, "stty size");
    await expectShellPrints(page, size);
    await snap(page, "node-shell");
  });
});
