import { chromium, type Browser, type Page } from "@playwright/test";
import { createLiveConnection } from "./connections";
import { live } from "./env";
import { expect, openConnection, test } from "./fixtures";
import {
  closeFind,
  terminal,
  terminalFind,
  typeInTerminal,
  waitConnected,
} from "./terminal-helpers";

// 127.0.0.1 counts as a secure context, so the page is served under a plain
// hostname instead: there the async Clipboard API does not exist, as on any
// plain-HTTP deployment.
const insecureHost = "shellcn-insecure.test";
let name = "";
let browser: Browser;

test.beforeAll(async ({ browser: shared }) => {
  const setup = await shared.newPage();
  ({ name } = await createLiveConnection(setup, "ssh"));
  await setup.close();
  browser = await chromium.launch({
    args: [`--host-resolver-rules=MAP ${insecureHost} 127.0.0.1`],
  });
});

test.afterAll(async () => {
  await browser?.close();
});

async function insecurePage(): Promise<{
  page: Page;
  copied: () => Promise<string[]>;
}> {
  const context = await browser.newContext({
    baseURL: `http://${insecureHost}:${live.serverPort}`,
    viewport: { width: 1440, height: 900 },
  });
  await context.addInitScript(() => {
    const copies: string[] = [];
    (window as unknown as { copies: string[] }).copies = copies;
    const exec = document.execCommand.bind(document);
    document.execCommand = (command: string, ...rest: unknown[]) => {
      if (command === "copy") {
        const el = document.activeElement as HTMLTextAreaElement | null;
        copies.push(el?.value ?? "");
      }
      return exec(command, ...(rest as [boolean?, string?]));
    };
  });
  const page = await context.newPage();
  await page.goto("/");
  await page.locator("#login-username").fill(live.admin.username);
  await page.locator("input[type=password]").first().fill(live.admin.password);
  await page.keyboard.press("Enter");
  const remindLater = page.getByRole("button", { name: "Remind me later" });
  const addConnection = page.getByRole("button", { name: "Add connection" });
  await remindLater.or(addConnection).first().waitFor();
  if (await remindLater.isVisible()) await remindLater.click();
  return {
    page,
    copied: () =>
      page.evaluate(() => (window as unknown as { copies: string[] }).copies),
  };
}

// Drags across the top rows of the terminal, where the commands just ran.
async function selectTopRows(page: Page): Promise<void> {
  const box = (await terminal(page).boundingBox())!;
  await page.mouse.move(box.x + 10, box.y + 6);
  await page.mouse.down();
  await page.mouse.move(box.x + box.width - 40, box.y + 140, { steps: 8 });
  await page.mouse.up();
}

function including(text: string) {
  return (copies: string[]) => copies.some((c) => c.includes(text));
}

test("copies terminal text on a plain-HTTP page", async () => {
  const { page, copied } = await insecurePage();
  expect(await page.evaluate(() => window.isSecureContext)).toBe(false);
  await openConnection(page, name);
  await waitConnected(page);
  await typeInTerminal(page, "clear; echo copy-me-$((6*7))");
  await terminalFind(page, "copy-me-42");
  await closeFind(page);

  // Keyboard shortcut.
  await selectTopRows(page);
  await page.keyboard.press("Control+Shift+C");
  await expect
    .poll(async () => including("copy-me-42")(await copied()))
    .toBe(true);
  await expect(page.getByText("Copied", { exact: true })).toBeVisible();

  // Toolbar button.
  const before = (await copied()).length;
  await selectTopRows(page);
  await page.getByRole("button", { name: "Copy selection" }).click();
  await expect.poll(async () => (await copied()).length).toBe(before + 1);

  // The app menu needs the async clipboard API, so the browser's own menu
  // stays and there is no Paste action that could only fail.
  await terminal(page).click({ button: "right" });
  await expect(page.getByRole("menu")).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Paste" })).toHaveCount(0);
  await page.keyboard.press("Escape");

  // Copy on select.
  await page.getByRole("button", { name: "Terminal settings" }).click();
  await page.getByLabel("Copy on select").click();
  await page.keyboard.press("Escape");
  await typeInTerminal(page, "clear; echo picked-$((9*9))");
  await terminalFind(page, "picked-81");
  await closeFind(page);
  const beforeSelect = (await copied()).length;
  await selectTopRows(page);
  await expect
    .poll(async () =>
      including("picked-81")((await copied()).slice(beforeSelect)),
    )
    .toBe(true);
  await page.context().close();
});
