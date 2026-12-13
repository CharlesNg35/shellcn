import type { APIRequestContext, Locator, Page } from "@playwright/test";
import { docker, targetContainer } from "./docker";
import { expect } from "./fixtures";
import { measureHeap } from "./heap";
import { parseMetrics } from "./server";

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
  const metrics = parseMetrics(await (await request.get("/metrics")).text());
  return {
    ws: metrics.shellcn_ws_connections ?? Number.NaN,
    goroutines: metrics.go_goroutines ?? Number.NaN,
  };
}

export async function heapUsedAfterGC(page: Page): Promise<number> {
  return (await measureHeap(page)).usedBytes;
}

// PIDs of the per-session sshd processes (one "tester@tty" each) on the target.
export function sshSessionPids(): Set<number> {
  const out = docker(
    "exec",
    targetContainer("ssh"),
    "sh",
    "-c",
    "ps -eo pid,args | awk '$2 ~ /^sshd/ && /tester@/ {print $1}'",
  );
  return new Set(out.split(/\s+/).filter(Boolean).map(Number));
}

export function newPids(now: Set<number>, before: Set<number>): number[] {
  return [...now].filter((pid) => !before.has(pid));
}

export async function openWorkspace(page: Page, name: string): Promise<void> {
  await page.getByRole("searchbox", { name: "Filter connections" }).fill(name);
  await page
    .getByRole("navigation", { name: "Connections" })
    .getByRole("button", { name: `Open ${name}`, exact: true })
    .click();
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
