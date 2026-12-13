import { expect, main, test } from "../smoke";
import {
  enableShellIntegration,
  waitConnected,
  watchHookFrames,
} from "../terminal-helpers";

// A command console, like a device CLI over telnet or serial, must never get
// the shell hook typed into it.
test("with the preference on, a command console is never typed into", async ({
  page,
  connectLive,
}) => {
  await enableShellIntegration(page);
  const hookFrames = watchHookFrames(page);
  await connectLive("redis");
  await main(page).getByRole("tab", { name: "Console" }).click();
  await waitConnected(page);
  await page.waitForTimeout(2_000);
  expect(hookFrames()).toBe(0);
});
