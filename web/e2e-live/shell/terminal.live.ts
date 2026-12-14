import { connectionSpecs } from "../connections";
import { docker, targetContainer } from "../docker";
import { snap } from "../snap";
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
  pasteIntoTerminal,
  terminal,
  terminalOutputHold,
  terminalFind,
  typeInTerminal,
  waitConnected,
} from "../terminal-helpers";

const name = uniqueName("live-ssh");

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

test("runs a command and shows its output", async ({ page }) => {
  await typeInTerminal(page, "echo live-marker-$((40+2))");
  await expectShellPrints(page, "live-marker-42");
});

test("survives a burst of multi-byte UTF-8 output", async ({ page }) => {
  const closes: string[] = [];
  page.on("websocket", (ws) => ws.on("close", () => closes.push(ws.url())));
  await typeInTerminal(
    page,
    "u=$(printf '\\303\\251\\360\\237\\232\\200\\346\\227\\245'); for i in $(seq 1 15); do u=$u$u; done; printf %s \"$u\" > /tmp/mb.txt; wc -c < /tmp/mb.txt; cat /tmp/mb.txt; echo; echo utf8-done-$((1+1))",
  );
  await expectShellPrints(page, "utf8-done-2");
  await typeInTerminal(page, "echo still-alive-$((3*3))");
  await expectShellPrints(page, "still-alive-9");
  expect(closes, "terminal websocket closed during output").toEqual([]);
});

test("draws Powerline glyphs from the bundled symbols font on the DOM renderer", async ({
  page,
}) => {
  const domRenderer =
    (await page.locator('.xterm[class*="xterm-dom-renderer-owner-"]').count()) >
    0;
  test.skip(!domRenderer, "WebGL draws Powerline glyphs itself");
  await typeInTerminal(
    page,
    "printf '\\356\\202\\260 seg \\356\\202\\262 \\356\\202\\240 main\\n'; echo powerline-$((6*7))",
  );
  await expectShellPrints(page, "powerline-42");
  await expect
    .poll(() =>
      page.evaluate(() =>
        [...document.fonts].some(
          (f) =>
            f.family.replace(/"/g, "") === "ShellCN Powerline Symbols" &&
            f.status === "loaded",
        ),
      ),
    )
    .toBe(true);
  await snap(page, "powerline-glyphs");
});

test("survives invalid UTF-8 bytes in the output", async ({ page }) => {
  const closes: string[] = [];
  page.on("websocket", (ws) => ws.on("close", () => closes.push(ws.url())));
  await typeInTerminal(
    page,
    "head -c 400000 /dev/urandom | tr -d '\\000-\\177'; echo; echo binary-done-$((2+2))",
  );
  await expectShellPrints(page, "binary-done-4");
  expect(closes, "terminal websocket closed during output").toEqual([]);
});

const expectedBytes = (text: string) =>
  [...new TextEncoder().encode(text)]
    .map((b) => `\\${b.toString(8).padStart(3, "0")}`)
    .join("");

test("accepts text inserted without key presses", async ({ page }) => {
  const inserted = "é日🚀";
  await terminal(page).click();
  await page.keyboard.type('[ "');
  await page.keyboard.insertText(inserted);
  await page.keyboard.type(
    `" = "$(printf '${expectedBytes(inserted)}')" ] && echo insert-ok-$((2+3)) || echo insert-bad-$((2+3))`,
  );
  await page.keyboard.press("Enter");
  await expectShellPrints(page, "insert-ok-5");
});

test("commits IME compositions once", async ({ page }) => {
  const committed = "日本";
  await terminal(page).click();
  await page.keyboard.type('[ "');
  const cdp = await page.context().newCDPSession(page);
  await cdp.send("Input.imeSetComposition", {
    text: "にほん",
    selectionStart: 3,
    selectionEnd: 3,
  });
  await cdp.send("Input.insertText", { text: committed });
  // An IME commit is never followed by a key press in the same tick.
  await page.waitForTimeout(100);
  await page.keyboard.type(
    `" = "$(printf '${expectedBytes(committed)}')" ] && echo ime-ok-$((3+4)) || echo ime-bad-$((3+4))`,
  );
  await page.keyboard.press("Enter");
  await expectShellPrints(page, "ime-ok-7");
});

test("leaves Ctrl+F to the shell", async ({ page }) => {
  await terminal(page).click();
  await page.keyboard.type("echo ctrlf-ok-$((1+1))");
  await page.keyboard.press("Control+A");
  for (let i = 0; i < 5; i++) await page.keyboard.press("Control+F");
  await page.keyboard.type("Z");
  await page.keyboard.press("Enter");
  await expect(
    page.getByRole("textbox", { name: "Find in terminal", exact: true }),
  ).toBeHidden();
  await expectShellPrints(page, "Zctrlf-ok-2");
  await closeFind(page);
  await terminal(page).click();
  await page.keyboard.press("Control+Shift+F");
  await expect(
    page.getByRole("textbox", { name: "Find in terminal", exact: true }),
  ).toBeFocused();
});

test("renders a bare line feed as a PTY does", async ({ page }) => {
  await typeInTerminal(page, "stty -onlcr; printf 'qz\\nwk\\r\\n'; stty onlcr");
  // Without CR translation the second line starts under the end of the first.
  await terminalFind(page, "  wk");
});

test("Ctrl+C stops a flood while output is paused", async ({ page }) => {
  const control: string[] = [];
  page.on("websocket", (ws) =>
    ws.on("framesent", ({ payload }) => {
      const text = String(payload);
      if (text.startsWith("\0")) control.push(JSON.parse(text.slice(1)).type);
    }),
  );
  await page.reload();
  await openConnection(page, name);
  await waitConnected(page);

  // xterm keeps up with a fast link on a fast machine; a throttled CPU stands
  // in for a slow client that falls behind.
  const cdp = await page.context().newCDPSession(page);
  await typeInTerminal(page, "yes flood-output-line-with-some-padding");
  await cdp.send("Emulation.setCPUThrottlingRate", { rate: 20 });
  await expect
    .poll(() => control.includes("pause"), { timeout: 20_000 })
    .toBe(true);
  // Interrupt while the server is still holding output back.
  await page.keyboard.press("Control+C");
  await typeInTerminal(page, "echo flood-stopped-$((4+4))");
  await cdp.send("Emulation.setCPUThrottlingRate", { rate: 1 });
  await expectShellPrints(page, "flood-stopped-8");
  expect(control).toContain("resume");
});

test("takes a paste larger than the input backlog while output is paused", async ({
  page,
}) => {
  test.setTimeout(240_000);
  const output = await terminalOutputHold(page);
  await page.reload();
  await openConnection(page, name);
  await waitConnected(page);

  // With output held, the flood stalls the shell before anything reads the
  // paste; past what SSH and the PTY hold, 8 MiB overfills the server's
  // 4 MiB input queue. head then counts what actually reached the shell.
  const bytes = 8 << 20;
  output.hold();
  await typeInTerminal(
    page,
    `yes flood-before-paste | head -n 100000; head -c ${bytes} > /dev/null; echo pasted-$((6*7))`,
  );
  await pasteIntoTerminal(page, bytes, 128);
  await page.waitForTimeout(3_000);
  output.release();

  await expect(async () => {
    await expectShellPrints(page, "pasted-42");
  }).toPass({ timeout: 180_000 });
  await expect(page.locator('[data-test="terminal-status"]')).toHaveText(
    "Connected",
  );
});

test("reconnects after the shell exits", async ({ page }) => {
  await typeInTerminal(page, "exit");
  const notice = page.locator('[data-test="terminal-connection-notice"]');
  await expect(notice).toContainText("Session ended");
  await notice.getByRole("button", { name: "Reconnect" }).click();
  await waitConnected(page);
  await expect(notice).toBeHidden();
  await typeInTerminal(page, "echo back-again-$((5+5))");
  await expectShellPrints(page, "back-again-10");
});

test("reconnects on the first try after the server drops the connection", async ({
  page,
}) => {
  const notice = page.locator('[data-test="terminal-connection-notice"]');
  // Ending every per-user sshd cuts the transport under the open session.
  docker("exec", targetContainer("ssh"), "pkill", "-f", "sshd[a-z.-]*: [^ ]+@");
  await expect(notice).toBeVisible({ timeout: 20_000 });
  await expect(notice).not.toContainText(/wait:|EOF|exit status/);
  await notice.getByRole("button", { name: "Reconnect" }).click();
  await waitConnected(page);
  await expect(notice).toBeHidden();
  await typeInTerminal(page, "echo after-drop-$((4+4))");
  await expectShellPrints(page, "after-drop-8");
});
