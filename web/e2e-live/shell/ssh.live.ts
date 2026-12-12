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
