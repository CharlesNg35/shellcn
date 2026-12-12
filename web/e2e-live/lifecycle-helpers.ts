import { execFileSync } from "node:child_process";
import type { APIRequestContext, Locator, Page } from "@playwright/test";
import { expect } from "./fixtures";

export interface SocketTracker {
  live(): number;
  opened(match?: RegExp): number;
}

export function trackWebSockets(page: Page): SocketTracker {
  const urls: string[] = [];
  let open = 0;
  page.on("websocket", (ws) => {
    urls.push(ws.url());
    open += 1;
    ws.on("close", () => {
      open -= 1;
    });
  });
  return {
    live: () => open,
    opened: (match) =>
      match ? urls.filter((u) => match.test(u)).length : urls.length,
  };
}

export interface ServerStats {
  ws: number;
  goroutines: number;
}

export async function serverStats(
  request: APIRequestContext,
): Promise<ServerStats> {
  const body = await (await request.get("/metrics")).text();
  const read = (name: string) => {
    const m = body.match(new RegExp(`^${name} (\\d+(?:\\.\\d+)?)`, "m"));
    if (!m) throw new Error(`metric ${name} missing`);
    return Number(m[1]);
  };
  return {
    ws: read("shellcn_ws_connections"),
    goroutines: read("go_goroutines"),
  };
}

export async function heapUsedAfterGC(page: Page): Promise<number> {
  const cdp = await page.context().newCDPSession(page);
  for (let i = 0; i < 3; i += 1) {
    await cdp.send("HeapProfiler.collectGarbage");
  }
  const usage = (await cdp.send("Runtime.getHeapUsage")) as {
    usedSize: number;
  };
  await cdp.detach();
  return usage.usedSize;
}

export function sshSessionsOnTarget(slot: string): number {
  const out = execFileSync(
    "docker",
    [
      "exec",
      `shellcn-live-${slot}-ssh-1`,
      "sh",
      "-c",
      "ps -eo args | grep -c '^sshd.*tester' || true",
    ],
    { encoding: "utf8" },
  );
  return Number(out.trim());
}

export async function openWorkspace(page: Page, name: string): Promise<void> {
  await page.locator("aside").getByRole("button", { name }).first().click();
  const main = page.getByRole("main");
  const connect = main.getByRole("button", { name: "Connect", exact: true });
  const disconnect = main.getByRole("button", { name: "Disconnect" });
  await expect(connect.or(disconnect).first()).toBeVisible();
  if (await connect.isVisible()) await connect.click();
  await expect(disconnect).toBeVisible();
}

export function tree(page: Page): Locator {
  return page.getByRole("main").getByRole("tree");
}

export async function clickTreeItem(page: Page, label: string): Promise<void> {
  await tree(page).getByText(label, { exact: true }).first().click();
}

// Opens a tree item as a permanent workbench tab and switches its detail view
// to the SQL tab, waiting until the query stream is connected.
export async function openSqlTab(page: Page, label: string): Promise<void> {
  await clickTreeItem(page, label);
  const active = page.locator("[data-active-tab='true']");
  await expect(active).toHaveAttribute("title", new RegExp(escape(label)));
  if ((await active.getAttribute("data-preview-tab")) === "true") {
    await active.dblclick();
    await expect(active).not.toHaveAttribute("data-preview-tab", "true");
  }
  await page.getByRole("main").getByRole("tab", { name: "SQL" }).click();
  await expect(sqlRunButton(page)).toBeEnabled();
}

export function sqlRunButton(page: Page): Locator {
  return page
    .getByRole("main")
    .getByRole("button", { name: /^(Execute|Run query)$/ });
}

export async function activateWorkbenchTab(
  page: Page,
  label: string,
): Promise<void> {
  await page
    .getByRole("main")
    .locator(`button[aria-label^="${label} -"], button[aria-label="${label}"]`)
    .first()
    .click();
}

export async function closeAllWorkbenchTabs(page: Page): Promise<number> {
  let closed = 0;
  const closeButtons = page
    .getByRole("main")
    .getByRole("button", { name: /^Close / });
  while ((await closeButtons.count()) > 0) {
    await closeButtons.first().click();
    closed += 1;
  }
  return closed;
}

function escape(text: string): string {
  return text.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}
