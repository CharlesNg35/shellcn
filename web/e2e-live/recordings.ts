import type { Page } from "@playwright/test";
import { live } from "./env";
import { expect, openConnection, uniqueName } from "./fixtures";
import { closeFind } from "./terminal-helpers";

export interface RecordedSession {
  connectionId: string;
  connectionName: string;
  recordingId: string;
}

interface RecordingRow {
  id: string;
  status: string;
  class: string;
}

async function csrf(page: Page): Promise<Record<string, string>> {
  const me = await page.request.get("/api/auth/me");
  const { csrfToken } = (await me.json()) as { csrfToken: string };
  return { "X-CSRF-Token": csrfToken };
}

// Fetches a trust-on-first-use value (an SSH host key) the way the form's
// probe does, for a connection created through the API.
async function probedValue(
  page: Page,
  protocol: string,
  field: string,
  config: Record<string, unknown>,
): Promise<unknown> {
  const res = await page.request.post(`/api/plugins/${protocol}/config/probe`, {
    headers: await csrf(page),
    data: { field, transport: "direct", config },
  });
  expect(res.status(), await res.text()).toBe(200);
  return ((await res.json()) as { value: unknown }).value;
}

async function createRecordedConnection(
  page: Page,
  protocol: string,
  config: Record<string, unknown>,
  recording: Record<string, string>,
): Promise<{ id: string; name: string }> {
  const name = uniqueName(`rec-${protocol}`);
  const res = await page.request.post("/api/connections", {
    headers: await csrf(page),
    data: { name, protocol, transport: "direct", config, recording },
  });
  expect(res.status(), await res.text()).toBe(201);
  const { id } = (await res.json()) as { id: string };
  return { id, name };
}

async function disconnect(page: Page): Promise<void> {
  await page
    .getByRole("main")
    .getByRole("button", { name: "Disconnect", exact: true })
    .click();
  await expect(
    page
      .getByRole("main")
      .getByRole("button", { name: "Connect", exact: true }),
  ).toBeVisible({ timeout: 30_000 });
}

async function finalizedRecording(
  page: Page,
  connectionId: string,
  recordingClass: string,
): Promise<string> {
  let id = "";
  await expect
    .poll(
      async () => {
        const res = await page.request.get(
          `/api/recordings?connection=${connectionId}&limit=10`,
        );
        const rows = (await res.json()) as RecordingRow[];
        const done = rows.find(
          (r) => r.class === recordingClass && r.status === "finalized",
        );
        id = done?.id ?? "";
        return id !== "";
      },
      { timeout: 60_000, message: `a finalized ${recordingClass} recording` },
    )
    .toBe(true);
  return id;
}

// Waits for text the shell prints later. The terminal's search counts matches
// when its query changes, so the query is re-entered until it finds the text.
async function waitForOutput(
  page: Page,
  text: string,
  timeout = 60_000,
): Promise<void> {
  await page.getByRole("button", { name: "Search terminal" }).click();
  const find = page.getByRole("textbox", {
    name: "Find in terminal",
    exact: true,
  });
  const count = page.locator('[data-test="terminal-search-count"]');
  await expect
    .poll(
      async () => {
        await find.fill("");
        await find.fill(text);
        return (await count.textContent())?.trim() ?? "";
      },
      { timeout, intervals: [1_000], message: `"${text}" printed` },
    )
    .toMatch(/^[1-9]\d* of \d+$/);
  await closeFind(page);
}

// Opens an SSH terminal with recording on, runs commands, disconnects and
// waits for the server's asciicast to be finalized.
export async function recordTerminal(
  page: Page,
  commands: string[],
  timeout = 60_000,
): Promise<RecordedSession> {
  const t = live.targets.ssh;
  const config = {
    host: t.host,
    port: t.port,
    auth: "password",
    user: t.user,
    password: t.password,
  };
  const conn = await createRecordedConnection(
    page,
    "ssh",
    { ...config, host_key: await probedValue(page, "ssh", "host_key", config) },
    { terminal: "auto" },
  );
  await page.goto("/");
  await openConnection(page, conn.name);
  const screen = page.locator(
    "[data-terminal-grid-pane]:visible .xterm-screen",
  );
  await expect(
    page.locator(
      '[data-terminal-grid-pane]:visible [data-test="terminal-status"]',
    ),
  ).toHaveText("Connected", { timeout: 60_000 });
  await screen.click();
  for (const command of commands) {
    await page.keyboard.type(command);
    await page.keyboard.press("Enter");
  }
  // Every command has run once the marker prints (built by the shell, so the
  // typed line itself does not match).
  await page.keyboard.type("echo rec-$((1+1))-done");
  await page.keyboard.press("Enter");
  await waitForOutput(page, "rec-2-done", timeout);
  await disconnect(page);
  return {
    connectionId: conn.id,
    connectionName: conn.name,
    recordingId: await finalizedRecording(page, conn.id, "terminal"),
  };
}

function desktopConfig(protocol: "vnc" | "rdp"): Record<string, unknown> {
  if (protocol === "rdp") {
    const t = live.targets.rdp;
    return {
      host: t.host,
      port: t.port,
      username: t.user,
      password: t.password,
      tls_verification: "insecure",
    };
  }
  const t = live.targets.vnc;
  return { host: t.host, port: t.port, auth: "password", password: t.password };
}

// Opens a remote desktop with recording on, keeps it up for `seconds` while
// the browser captures it, disconnects and waits for the upload to be
// finalized. during runs while the desktop is up, e.g. to make it repaint.
export async function recordDesktop(
  page: Page,
  seconds: number,
  protocol: "vnc" | "rdp" = "vnc",
  during?: () => Promise<void>,
): Promise<RecordedSession> {
  const conn = await createRecordedConnection(
    page,
    protocol,
    desktopConfig(protocol),
    { desktop: "auto" },
  );
  await page.goto("/");
  await openConnection(page, conn.name);
  await expect(page.getByRole("main").getByTestId("desktop-status")).toHaveText(
    "Connected",
    { timeout: 60_000 },
  );
  const until = Date.now() + seconds * 1_000;
  await during?.();
  await page.waitForTimeout(Math.max(0, until - Date.now()));
  await disconnect(page);
  return {
    connectionId: conn.id,
    connectionName: conn.name,
    recordingId: await finalizedRecording(page, conn.id, "desktop"),
  };
}
