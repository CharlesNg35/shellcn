import { connectionSpecs } from "../connections";
import { pluginManifest } from "../manifest";
import {
  createConnection,
  expect,
  openConnection,
  test,
  uniqueName,
} from "../fixtures";

const name = uniqueName("live-ssh-grid");

test.beforeAll(async ({ browser }) => {
  const page = await browser.newPage();
  const manifest = await pluginManifest(page.request, "ssh");
  await createConnection(
    page,
    manifest.title,
    name,
    connectionSpecs.ssh.fields(manifest),
  );
  await page.close();
});

test("splitting keeps running panes and closing a pane ends only its shell", async ({
  page,
}) => {
  await openConnection(page, name);
  const panes = page.locator("[data-terminal-grid-pane]");
  const status = page.locator('[data-test="terminal-status"]');
  await expect(status.first()).toHaveText("Connected", { timeout: 20_000 });

  await panes.first().getByRole("application").click();
  await page.keyboard.type("export PANE_MARK=first; echo pane-one-$((1+1))");
  await page.keyboard.press("Enter");

  const sockets: string[] = [];
  page.on("websocket", (ws) => sockets.push(ws.url()));
  await page.getByRole("button", { name: "Split active pane right" }).click();
  await expect(panes).toHaveCount(2);
  await expect(status).toHaveText(["Connected", "Connected"], {
    timeout: 20_000,
  });
  expect(sockets, "only the new pane opens a socket").toHaveLength(1);

  // The first pane is the same shell, not a reconnected one.
  await panes.first().getByRole("application").click();
  await page.keyboard.type(
    '[ "$PANE_MARK" = first ] && echo same-shell-$((2+3))',
  );
  await page.keyboard.press("Enter");
  const first = panes.first();
  await first.getByRole("button", { name: "Search terminal" }).click();
  await first
    .getByRole("textbox", { name: "Find in terminal", exact: true })
    .fill("same-shell-5");
  await expect(first.locator('[data-test="terminal-search-count"]')).toHaveText(
    /^1 of 1$/,
  );

  await page
    .locator('[data-terminal-grid-pane][aria-label$="(active)"]')
    .getByRole("button", { name: "Close pane" })
    .click();
  await expect(panes).toHaveCount(1);

  // The remaining pane is still a live shell.
  const remaining = panes.first();
  await expect(remaining.locator('[data-test="terminal-status"]')).toHaveText(
    "Connected",
  );
  await remaining.getByRole("application").click();
  await page.keyboard.type("echo still-alive-$((3+4))");
  await page.keyboard.press("Enter");
  await remaining.getByRole("button", { name: "Search terminal" }).click();
  await remaining
    .getByRole("textbox", { name: "Find in terminal", exact: true })
    .fill("still-alive-7");
  await expect(
    remaining.locator('[data-test="terminal-search-count"]'),
  ).toHaveText(/^1 of 1$/);
});

test("splits from the keyboard and broadcasts typed input to every pane", async ({
  page,
}) => {
  await openConnection(page, name);
  const panes = page.locator("[data-terminal-grid-pane]");
  const status = page.locator('[data-test="terminal-status"]');
  await expect(status.first()).toHaveText("Connected", { timeout: 20_000 });
  if ((await panes.count()) > 1) {
    await page
      .getByRole("button", { name: "Reset terminal workspace" })
      .click();
    await page.getByRole("button", { name: "Reset", exact: true }).click();
  }
  await expect(panes).toHaveCount(1);

  await panes.first().getByRole("application").click();
  await page.keyboard.press("Control+Shift+D");
  await expect(panes).toHaveCount(2);
  await expect(status).toHaveText(["Connected", "Connected"], {
    timeout: 20_000,
  });
  await page.keyboard.press("Control+Shift+BracketRight");
  await expect(panes.first()).toHaveAttribute("aria-label", /\(active\)$/);

  await page.keyboard.press("Control+Shift+B");
  await expect(page.locator('[data-test="terminal-broadcast"]')).toHaveText(
    "Broadcasting to 2 panes",
  );
  await page.keyboard.type("echo broadcast-$((5*5))");
  await page.keyboard.press("Enter");
  for (const pane of [panes.first(), panes.last()]) {
    await pane.getByRole("button", { name: "Search terminal" }).click();
    await pane
      .getByRole("textbox", { name: "Find in terminal", exact: true })
      .fill("broadcast-25");
    await expect(
      pane.locator('[data-test="terminal-search-count"]'),
    ).toHaveText(/^1 of 1$/);
    await pane.getByRole("button", { name: "Close search" }).click();
  }

  await page
    .getByRole("button", { name: "Broadcast input to all panes" })
    .click();
  await expect(page.locator('[data-test="terminal-broadcast"]')).toHaveCount(0);
  await panes.last().getByRole("application").click();
  await page.keyboard.press("Control+Shift+X");
  await expect(panes).toHaveCount(1);
});

test("broadcast mirrors what the user types, never a terminal's own replies", async ({
  page,
}) => {
  const sent: string[] = [];
  page.on("websocket", (ws) =>
    ws.on("framesent", ({ payload }) => {
      if (typeof payload === "string") sent.push(payload);
    }),
  );
  await openConnection(page, name);
  const panes = page.locator("[data-terminal-grid-pane]");
  const status = page.locator('[data-test="terminal-status"]');
  await expect(status.first()).toHaveText("Connected", { timeout: 20_000 });
  if ((await panes.count()) > 1) {
    await page
      .getByRole("button", { name: "Reset terminal workspace" })
      .click();
    await page.getByRole("button", { name: "Reset", exact: true }).click();
  }
  await expect(panes).toHaveCount(1);
  await expect(status).toHaveText("Connected", { timeout: 20_000 });
  await page.getByRole("button", { name: "Split active pane right" }).click();
  await expect(status).toHaveText(["Connected", "Connected"], {
    timeout: 20_000,
  });

  // The first pane's shell asks its terminal for a device report, which xterm
  // answers on its own while the user is in the other pane with broadcast on.
  await panes.first().getByRole("application").click();
  await page.keyboard.type("sleep 2; printf '\\033[c'");
  await page.keyboard.press("Enter");
  await panes.last().getByRole("application").click();
  await page.keyboard.press("Control+Shift+B");
  await expect(page.locator('[data-test="terminal-broadcast"]')).toBeVisible();
  const reply = (frame: string) => frame.includes("\u001b[?1;2c");
  await expect
    .poll(() => sent.filter(reply).length, { timeout: 10_000 })
    .toBe(1);

  // Frames are reported in order, so once both copies of this Enter are seen
  // nothing sent before them is still pending. The first pane's shell read its
  // own reply as typed text, so the line is cleared first.
  await page.keyboard.press("Control+U");
  await page.keyboard.type("echo after-reply");
  await page.keyboard.press("Enter");
  await expect
    .poll(() => sent.filter((frame) => frame === "\r").length)
    .toBeGreaterThanOrEqual(3);
  expect(sent.filter(reply)).toHaveLength(1);
  for (const pane of [panes.first(), panes.last()]) {
    await pane.getByRole("button", { name: "Search terminal" }).click();
    await pane
      .getByRole("textbox", { name: "Find in terminal", exact: true })
      .fill("after-reply");
    await expect(
      pane.locator('[data-test="terminal-search-count"]'),
    ).toHaveText(/ of 2$/);
    await pane.getByRole("button", { name: "Close search" }).click();
  }
});

test("broadcast mirrors Korean IME compositions and the text typed after them", async ({
  page,
}) => {
  await openConnection(page, name);
  const panes = page.locator("[data-terminal-grid-pane]");
  const status = page.locator('[data-test="terminal-status"]');
  await expect(status.first()).toHaveText("Connected", { timeout: 20_000 });
  if ((await panes.count()) > 1) {
    await page
      .getByRole("button", { name: "Reset terminal workspace" })
      .click();
    await page.getByRole("button", { name: "Reset", exact: true }).click();
  }
  await expect(panes).toHaveCount(1);
  await expect(status).toHaveText("Connected", { timeout: 20_000 });
  await page.getByRole("button", { name: "Split active pane right" }).click();
  await expect(status).toHaveText(["Connected", "Connected"], {
    timeout: 20_000,
  });
  await panes.last().getByRole("application").click();
  await page.keyboard.press("Control+Shift+B");
  await expect(page.locator('[data-test="terminal-broadcast"]')).toBeVisible();

  const cdp = await page.context().newCDPSession(page);
  await page.keyboard.type("echo ime-");
  for (const text of ["ㅎ", "하", "한"]) {
    await cdp.send("Input.imeSetComposition", {
      text,
      selectionStart: 1,
      selectionEnd: 1,
    });
  }
  // A plain key ends the composition: xterm sends the composed text from that
  // keydown, before compositionend announces it.
  await page.keyboard.type("2-$((3*4))");
  await page.keyboard.press("Enter");

  for (const pane of [panes.first(), panes.last()]) {
    await pane.getByRole("button", { name: "Search terminal" }).click();
    await pane
      .getByRole("textbox", { name: "Find in terminal", exact: true })
      .fill("ime-한2-12");
    await expect(
      pane.locator('[data-test="terminal-search-count"]'),
    ).toHaveText(/^1 of 1$/);
    await pane.getByRole("button", { name: "Close search" }).click();
  }
});
