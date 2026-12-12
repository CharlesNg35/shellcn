import { createLiveConnection } from "../connections";
import { openConnection } from "../fixtures";
import {
  expect,
  terminalShows,
  test,
  typeInTerminal,
  waitForPrompt,
} from "../smoke";

let name = "";

test.beforeAll(async ({ browser }) => {
  const page = await browser.newPage();
  ({ name } = await createLiveConnection(page, "ssh"));
  await page.close();
});

test("runs a command and shows its output", async ({ page }) => {
  await openConnection(page, name);
  await waitForPrompt(page);
  await typeInTerminal(page, "echo live-marker-$((40+2))");
  await terminalShows(page, "live-marker-42");
});

test("survives a burst of multi-byte UTF-8 output", async ({ page }) => {
  test.fail(true, "terminal output frames can split a UTF-8 sequence");
  const closes: string[] = [];
  page.on("websocket", (ws) => ws.on("close", () => closes.push(ws.url())));
  await openConnection(page, name);
  await waitForPrompt(page);
  await typeInTerminal(
    page,
    "u=$(printf '\\303\\251\\360\\237\\232\\200\\346\\227\\245'); for i in $(seq 1 15); do u=$u$u; done; printf %s \"$u\" > /tmp/mb.txt; wc -c < /tmp/mb.txt; cat /tmp/mb.txt; echo; echo utf8-done-$((1+1))",
  );
  await terminalShows(page, "utf8-done-2");
  await typeInTerminal(page, "echo still-alive-$((3*3))");
  await terminalShows(page, "still-alive-9");
  expect(closes, "terminal websocket closed during output").toEqual([]);
});
