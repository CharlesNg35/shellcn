import { readFile } from "node:fs/promises";
import { connectionSpecs } from "../connections";
import { pluginManifest } from "../manifest";
import {
  createConnection,
  expect,
  openConnection,
  test,
  uniqueName,
} from "../fixtures";
import {
  closeFind,
  expectShellPrints,
  typeInTerminal,
  waitConnected,
} from "../terminal-helpers";

const name = uniqueName("live-ssh-tools");

test.beforeAll(async ({ browser }) => {
  const page = await browser.newPage();
  const manifest = await pluginManifest(page.request, "ssh");
  await createConnection(page, manifest.title, name, {
    ...connectionSpecs.ssh.fields(manifest),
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

test("output arriving under an open regex search is probed before it is searched", async ({
  page,
}) => {
  await typeInTerminal(page, "clear");
  await page.getByRole("button", { name: "Search terminal" }).click();
  await page.getByRole("button", { name: "Use regular expression" }).click();
  const find = page.getByRole("textbox", {
    name: "Find in terminal",
    exact: true,
  });
  await find.fill("(a+)+$");
  const count = page.locator('[data-test="terminal-search-count"]');
  await expect(count).toHaveText("No results");
  await page.evaluate(() => {
    const store = window as unknown as { longTasks: number[] };
    store.longTasks = [];
    new PerformanceObserver((list) => {
      for (const entry of list.getEntries()) {
        store.longTasks.push(entry.duration);
      }
    }).observe({ type: "longtask" });
  });

  // Find stays open while the shell prints a line the pattern backtracks on.
  await page.locator(".xterm-screen").click();
  await page.keyboard.type("sleep 1; printf 'a%.0s' $(seq 30); echo '!'");
  await page.keyboard.press("Enter");
  await expect(count).toHaveText("Pattern too slow", { timeout: 10_000 });
  const longest = await page.evaluate(() =>
    Math.max(0, ...(window as unknown as { longTasks: number[] }).longTasks),
  );
  expect(longest).toBeLessThan(500);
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

test("the pane toolbar is one tab stop that arrows move through", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const toolbar = page.getByRole("toolbar", { name: /controls$/ }).first();
  const stops = toolbar.locator('button[tabindex="0"]');
  await expect(stops).toHaveCount(1);
  await expect(toolbar.locator('button[tabindex="-1"]').first()).toBeAttached();

  await stops.focus();
  const first = await page.evaluate(
    () => document.activeElement?.getAttribute("aria-label") ?? "",
  );
  await page.keyboard.press("ArrowRight");
  const next = await page.evaluate(
    () => document.activeElement?.getAttribute("aria-label") ?? "",
  );
  expect(next).not.toBe(first);
  await expect(toolbar.locator('button[tabindex="0"]')).toHaveAttribute(
    "aria-label",
    next,
  );
  await page.keyboard.press("End");
  await page.keyboard.press("Home");
  await expect(page.locator(":focus")).toHaveAttribute("aria-label", first);
});
