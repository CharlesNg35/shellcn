import type { Page } from "@playwright/test";
import { live } from "./env";
import {
  createConnection,
  expect,
  openConnection,
  test,
  uniqueName,
} from "./fixtures";

const name = uniqueName("live-ssh");

async function terminalFind(page: Page, text: string): Promise<void> {
  const find = page.getByLabel("Find in terminal");
  if (!(await find.isVisible().catch(() => false))) {
    await page.getByRole("button", { name: "Show terminal controls" }).click();
    await page.getByRole("button", { name: "Search terminal" }).click();
  }
  await find.fill(text);
  await expect(page.getByText(/^[1-9]\d*\/\d+$/)).toBeVisible();
}

async function typeInTerminal(page: Page, line: string): Promise<void> {
  await page.getByRole("application", { name: "Terminal session" }).click();
  await page.keyboard.type(line);
  await page.keyboard.press("Enter");
}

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

test("runs a command and shows its output", async ({ page }) => {
  await openConnection(page, name);
  await typeInTerminal(page, "echo live-marker-$((40+2))");
  await terminalFind(page, "live-marker-42");
});

test("survives a burst of multi-byte UTF-8 output", async ({ page }) => {
  test.fail(true, "terminal output frames can split a UTF-8 sequence");
  const closes: string[] = [];
  page.on("websocket", (ws) => ws.on("close", () => closes.push(ws.url())));
  await openConnection(page, name);
  await typeInTerminal(
    page,
    "u=$(printf '\\303\\251\\360\\237\\232\\200\\346\\227\\245'); for i in $(seq 1 15); do u=$u$u; done; printf %s \"$u\" > /tmp/mb.txt; wc -c < /tmp/mb.txt; cat /tmp/mb.txt; echo; echo utf8-done-$((1+1))",
  );
  await terminalFind(page, "utf8-done-2");
  await typeInTerminal(page, "echo still-alive-$((3*3))");
  await terminalFind(page, "still-alive-9");
  expect(closes, "terminal websocket closed during output").toEqual([]);
});
