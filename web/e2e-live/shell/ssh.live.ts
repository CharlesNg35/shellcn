import { liveShot } from "../screens";
import {
  expect,
  main,
  terminalShows,
  test,
  typeInTerminal,
  waitForPrompt,
} from "../smoke";

test("ssh smoke: terminal runs a command and files list the home", async ({
  page,
  connectLive,
}) => {
  await connectLive("ssh");
  await waitForPrompt(page);
  const marker = `smoke-file-${Date.now().toString(36)}`;
  await typeInTerminal(page, `touch ~/${marker} && echo smoke-$((6*7))`);
  await terminalShows(page, "smoke-42");

  await main(page).getByRole("tab", { name: "Files" }).click();
  await expect(main(page).getByText(marker, { exact: true })).toBeVisible({
    timeout: 20_000,
  });
});

test("ssh: keystrokes typed while the terminal is connecting reach the shell", async ({
  page,
  connectLive,
}) => {
  let release = () => {};
  const held = new Promise<void>((resolve) => (release = resolve));
  await page.route("**/api/connections/*/tickets", async (route) => {
    await held;
    await route.continue();
  });
  await connectLive("ssh");
  const terminal = page.getByRole("application", { name: "Terminal session" });
  await expect(terminal).toBeVisible({ timeout: 30_000 });
  await terminal.click();
  await page.keyboard.type("echo early-$((5*5))");
  await page.keyboard.press("Enter");
  release();
  await terminalShows(page, "early-25");
});

test("ssh: an oversized paste while connecting is discarded whole", async ({
  page,
  connectLive,
}) => {
  let release = () => {};
  const held = new Promise<void>((resolve) => (release = resolve));
  await page.route("**/api/connections/*/tickets", async (route) => {
    await held;
    await route.continue();
  });
  await connectLive("ssh");
  const terminal = page.getByRole("application", { name: "Terminal session" });
  await expect(terminal).toBeVisible({ timeout: 30_000 });
  await terminal.click();
  await page.keyboard.type("echo spliced-");
  await terminal.locator("textarea").evaluate((el, text) => {
    const data = new DataTransfer();
    data.setData("text/plain", text);
    el.dispatchEvent(
      new ClipboardEvent("paste", {
        clipboardData: data,
        bubbles: true,
        cancelable: true,
      }),
    );
  }, "x".repeat(5000));
  await page.keyboard.type("$((6*6))");
  await page.keyboard.press("Enter");
  const notice = page.getByRole("alert").filter({
    hasText: "Input discarded while connecting",
  });
  await expect(notice).toBeVisible();
  await liveShot(page, "terminal-input-discarded");
  release();
  await expect(notice).toBeHidden({ timeout: 30_000 });
  await terminal.click();
  await page.keyboard.type("echo after-$((3+4))");
  await page.keyboard.press("Enter");
  await terminalShows(page, "after-7");
});

test("ssh: the file browser names owners and groups", async ({
  page,
  connectLive,
}) => {
  await connectLive("ssh");
  await main(page).getByRole("tab", { name: "Files" }).click();
  await main(page).locator("button[data-row]").first().click();
  await page.keyboard.press("ControlOrMeta+l");
  await main(page).getByRole("textbox", { name: "Folder path" }).fill("/etc");
  await page.keyboard.press("Enter");
  const passwd = main(page).getByRole("button", {
    name: "Select passwd",
    exact: true,
  });
  await expect(passwd).toBeVisible({ timeout: 20_000 });
  // Owner and group are both root, which the column shows once.
  await expect(passwd).toContainText(/r--root\d/);
});
