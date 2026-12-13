import type { Page, WebSocketRoute } from "@playwright/test";
import { expect } from "./fixtures";

export function terminal(page: Page) {
  return page.getByRole("application", { name: "Terminal session" });
}

export async function waitConnected(page: Page): Promise<void> {
  await expect(page.locator('[data-test="terminal-status"]')).toHaveText(
    "Connected",
    {
      timeout: 20_000,
    },
  );
}

export async function terminalFind(page: Page, text: string): Promise<void> {
  const find = page.getByRole("textbox", {
    name: "Find in terminal",
    exact: true,
  });
  if (!(await find.isVisible().catch(() => false))) {
    await page.getByRole("button", { name: "Search terminal" }).click();
  }
  await find.fill(text);
  await expect(page.locator('[data-test="terminal-search-count"]')).toHaveText(
    /^[1-9]\d* of \d+$/,
  );
}

export async function closeFind(page: Page): Promise<void> {
  const find = page.getByRole("textbox", {
    name: "Find in terminal",
    exact: true,
  });
  if (await find.isVisible().catch(() => false)) {
    await page.getByRole("button", { name: "Close search" }).click();
  }
}

export async function typeInTerminal(page: Page, line: string): Promise<void> {
  await closeFind(page);
  await terminal(page).click();
  await page.keyboard.type(line);
  await page.keyboard.press("Enter");
}

// Output is checked through a computed value ($((...))) so the typed command
// line itself can never satisfy the search.
export async function expectShellPrints(
  page: Page,
  text: string,
): Promise<void> {
  await terminalFind(page, text);
}

// Proxies the page's stream sockets so a test can hold the server's output
// paused for as long as it likes: hold() sends "pause" and swallows the
// page's own "resume" frames until release(). `forwarded` lists the page's
// control frames that did reach the server, so a test can wait for one before
// releasing. Call it before the stream opens.
export async function terminalOutputHold(page: Page): Promise<{
  forwarded: string[];
  hold: () => void;
  release: () => void;
}> {
  let server: WebSocketRoute | undefined;
  let holding = false;
  const forwarded: string[] = [];
  await page.routeWebSocket(/\/api\/connections\/.+\/x\//, (ws) => {
    const upstream = ws.connectToServer();
    server = upstream;
    ws.onMessage((message) => {
      const text = typeof message === "string" ? message : "";
      if (holding && text.startsWith("\0") && text.includes('"resume"')) {
        return;
      }
      if (text.startsWith("\0")) forwarded.push(text);
      upstream.send(message);
    });
  });
  return {
    forwarded,
    hold: () => {
      if (!server) throw new Error("no terminal stream to hold");
      holding = true;
      server.send('\0{"type":"pause"}');
    },
    release: () => {
      holding = false;
      server?.send('\0{"type":"resume"}');
    },
  };
}

// Pastes `bytes` of text through xterm's own paste handling, as one clipboard
// paste would: `lineLength`-byte lines ending in a newline, or a single line
// when lineLength is 0. The text is built in the page so megabytes do not
// cross the test channel.
export async function pasteIntoTerminal(
  page: Page,
  bytes: number,
  lineLength = 0,
): Promise<void> {
  const text =
    lineLength > 0
      ? ("x".repeat(lineLength - 1) + "\n").repeat(bytes / lineLength)
      : "x".repeat(bytes);
  await pasteTextIntoTerminal(page, text);
}

// pasteTextIntoTerminal pastes as the clipboard does, so a terminal in
// bracketed paste mode receives it marked as a paste.
export async function pasteTextIntoTerminal(
  page: Page,
  text: string,
): Promise<void> {
  await terminal(page)
    .locator("textarea.xterm-helper-textarea")
    .evaluate((input, text) => {
      const data = new DataTransfer();
      data.setData("text/plain", text);
      input.dispatchEvent(
        new ClipboardEvent("paste", {
          clipboardData: data,
          bubbles: true,
          cancelable: true,
        }),
      );
    }, text);
}

export const SHELL_HOOK = "__shellcn_osc7";

// Turns on "Report the shell's folder" before the app reads its preferences.
export async function enableShellIntegration(page: Page): Promise<void> {
  await page.addInitScript(() => {
    const key = "shellcn.terminal.preferences";
    const stored = JSON.parse(localStorage.getItem(key) ?? "{}");
    localStorage.setItem(
      key,
      JSON.stringify({ ...stored, shellIntegration: true }),
    );
  });
}

// Counts the frames the page sends on any socket that carry the shell hook.
export function watchHookFrames(page: Page): () => number {
  let count = 0;
  page.on("websocket", (ws) =>
    ws.on("framesent", (frame) => {
      const text =
        typeof frame.payload === "string"
          ? frame.payload
          : frame.payload.toString("utf8");
      if (text.includes(SHELL_HOOK)) count += 1;
    }),
  );
  return () => count;
}
