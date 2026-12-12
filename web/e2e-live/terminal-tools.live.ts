import { readFile } from "node:fs/promises";
import { live } from "./env";
import {
  createConnection,
  expect,
  openConnection,
  test,
  uniqueName,
} from "./fixtures";
import {
  closeFind,
  expectShellPrints,
  typeInTerminal,
  waitConnected,
} from "./terminal-helpers";

const name = uniqueName("live-ssh-tools");

test.beforeAll(async ({ browser }) => {
  const page = await browser.newPage();
  const { ssh } = live.targets;
  await createConnection(page, "SSH", name, {
    host: ssh.host,
    port: ssh.port,
    user: ssh.user,
    host_key_verification: { select: "Do not verify (unsafe)" },
    password: ssh.password,
  });
  await page.close();
});

test.beforeEach(async ({ page }) => {
  await openConnection(page, name);
  await waitConnected(page);
});

test("a catastrophic regex is refused without freezing the tab", async ({
  page,
}) => {
  await typeInTerminal(page, "printf 'a%.0s' $(seq 40); echo '!'");
  await typeInTerminal(page, "printf '=%.0s' $(seq 60); echo");
  await page.getByRole("button", { name: "Search terminal" }).click();
  await page.getByRole("button", { name: "Use regular expression" }).click();
  const find = page.getByRole("textbox", {
    name: "Find in terminal",
    exact: true,
  });
  await find.fill("(a+)+$");
  const count = page.locator('[data-test="terminal-search-count"]');
  await expect(count).toHaveText("Pattern too slow", { timeout: 5_000 });

  // The main thread never ran the pattern: a timer still fires on time.
  const lag = await page.evaluate(async () => {
    const start = performance.now();
    await new Promise((resolve) => setTimeout(resolve, 50));
    return performance.now() - start;
  });
  expect(lag).toBeLessThan(500);

  await find.fill("a{40}!");
  await expect(count).toHaveText(/^1 of 1$/);
  await closeFind(page);
});

test("saves the terminal output as a text file", async ({ page }) => {
  await typeInTerminal(page, "echo saved-$((8*8))");
  await expectShellPrints(page, "saved-64");
  await closeFind(page);
  const [download] = await Promise.all([
    page.waitForEvent("download"),
    page.getByRole("button", { name: "Save output" }).click(),
  ]);
  expect(download.suggestedFilename()).toMatch(/\.txt$/);
  const text = await readFile((await download.path())!, "utf8");
  expect(text).toContain("saved-64");
});
