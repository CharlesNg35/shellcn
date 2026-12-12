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
