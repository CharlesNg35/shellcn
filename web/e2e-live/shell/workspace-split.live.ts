import { snap, snapCurrent } from "../snap";
import {
  expect,
  main,
  terminal,
  terminalShows,
  test,
  typeInTerminal,
  waitForPrompt,
} from "../smoke";

const sidePane = (page: import("@playwright/test").Page) =>
  page.locator('[data-test="dock-side"]');

test("split: the Files tab moves beside the terminal, survives a reload, takes focus by key and returns", async ({
  page,
  connectLive,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await connectLive("ssh");
  await waitForPrompt(page);
  const marker = `split-file-${Date.now().toString(36)}`;
  await typeInTerminal(page, `touch ~/${marker} && echo split-$((6*7))`);
  await terminalShows(page, "split-42");

  const filesTab = main(page).getByRole("tab", { name: "Files", exact: true });
  await filesTab.dragTo(
    main(page).locator('[data-test="workspace-tabs-pane"]'),
    {
      targetPosition: { x: 1000, y: 400 },
    },
  );
  const side = sidePane(page);
  await expect(side).toBeVisible();
  await expect(side.getByText(marker, { exact: true })).toBeVisible({
    timeout: 20_000,
  });
  await expect(terminal(page)).toBeVisible();
  const mainBox = await main(page)
    .locator('[data-test="workspace-tabs-pane"]')
    .boundingBox();
  const sideBox = await side.boundingBox();
  expect(sideBox!.x).toBeGreaterThan(mainBox!.x + mainBox!.width - 8);
  expect(sideBox!.width).toBeGreaterThan(400);
  await terminalShows(page, "split-42");
  await expect(
    main(page).getByRole("tab", { name: "Files", exact: true }),
  ).toHaveCount(0);
  await expect(
    main(page).locator('[data-test="side-tab-link-files"]'),
  ).toBeVisible();
  await snap(page, "split-terminal-files");

  await page.reload();
  await main(page)
    .getByRole("button", { name: "Connect", exact: true })
    .click();
  await expect(sidePane(page)).toBeVisible({ timeout: 30_000 });
  await expect(sidePane(page).getByText(marker, { exact: true })).toBeVisible({
    timeout: 20_000,
  });

  await sidePane(page)
    .locator('[data-test="dock-tab-tab:files"] button')
    .first()
    .focus();
  await page.keyboard.press("Alt+Comma");
  await expect(
    main(page).locator('[data-test="workspace-tabs-pane"]'),
  ).toBeFocused();
  await page.keyboard.press("Alt+Comma");
  await expect(sidePane(page)).toBeFocused();

  await sidePane(page).locator('[data-test="dock-to-bottom"]').click();
  await expect(sidePane(page)).toHaveCount(0);
  await expect(
    main(page).getByRole("tab", { name: "Files", exact: true }),
  ).toHaveAttribute("aria-selected", "true");
  await expect(main(page).getByText(marker, { exact: true })).toBeVisible();
  await snap(page, "split-returned");
});

test("split: the Terminal tab moved to the side is the same shell, not a second one", async ({
  page,
  connectLive,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await connectLive("ssh");
  await waitForPrompt(page);
  await typeInTerminal(page, "echo before-$((20+1))");
  await terminalShows(page, "before-21");
  const sockets: string[] = [];
  page.on("websocket", (ws) => sockets.push(ws.url()));

  await main(page).locator('[data-test="tab-to-side"]').click();
  const side = sidePane(page);
  await expect(
    side.getByRole("application", { name: "Terminal session" }),
  ).toBeVisible();
  await terminalShows(page, "before-21");
  await expect(terminal(page)).toHaveCount(1);
  await typeInTerminal(page, "echo after-$((20+2))");
  await terminalShows(page, "after-22");
  expect(sockets).toEqual([]);
  await expect(
    main(page).getByRole("tab", { name: "Terminal", exact: true }),
  ).toHaveCount(0);
  await main(page).locator('[data-test="side-tab-link-terminal"]').click();
  await expect(side).toBeFocused();
  await snap(page, "split-terminal-moved");
});

test("split: the gutter resizes from the keyboard, and a narrow window folds the split", async ({
  page,
  connectLive,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await connectLive("ssh");
  await waitForPrompt(page);
  await main(page).getByRole("tab", { name: "Files", exact: true }).click();
  await main(page).locator('[data-test="tab-to-side"]').click();
  const side = sidePane(page);
  await expect(side).toBeVisible();

  const gutter = page.getByRole("separator", { name: "Resize side pane" });
  await expect(gutter).toHaveAttribute("aria-orientation", "vertical");
  const before = (await side.boundingBox())!.width;
  await gutter.focus();
  for (let i = 0; i < 5; i++) await page.keyboard.press("ArrowLeft");
  await expect
    .poll(async () => (await side.boundingBox())!.width)
    .toBeGreaterThan(before + 80);
  await expect(gutter).toHaveAttribute("aria-valuenow", /^40(\.0+)?$/);
  await page.keyboard.press("Home");
  await expect(gutter).toHaveAttribute("aria-valuetext", "Side pane 80%");
  await page.keyboard.press("End");
  await expect(gutter).toHaveAttribute("aria-valuetext", "Side pane 20%");
  await snap(page, "split-keyboard-resized");

  await page.setViewportSize({ width: 900, height: 800 });
  await expect(side).toHaveCount(0);
  await expect(
    main(page).getByRole("tab", { name: "Files", exact: true }),
  ).toBeVisible();
  await snapCurrent(page, "split-narrow-folded");
  await page.setViewportSize({ width: 1440, height: 900 });
  await expect(sidePane(page)).toBeVisible();
  await expect(
    main(page).getByRole("tab", { name: "Files", exact: true }),
  ).toHaveCount(0);
});

test("split: focus follows a tab moved by keyboard, both ways", async ({
  page,
  connectLive,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await connectLive("ssh");
  await waitForPrompt(page);
  const filesTab = main(page).getByRole("tab", { name: "Files", exact: true });
  await filesTab.click();
  const toSide = main(page).locator('[data-test="tab-to-side"]');
  const sideFiles = sidePane(page)
    .locator('[data-test="dock-tab-tab:files"] button')
    .first();

  await toSide.focus();
  await page.keyboard.press("Enter");
  await expect(sideFiles).toBeFocused();
  // The strip's Return is the one way back; the tab has no second ✕ for it.
  await expect(
    sidePane(page).getByRole("button", { name: /^(Close|Return) Files/ }),
  ).toHaveCount(0);

  await sidePane(page).locator('[data-test="dock-to-bottom"]').focus();
  await page.keyboard.press("Enter");
  await expect(sidePane(page)).toHaveCount(0);
  await expect(filesTab).toBeFocused();
  await expect(filesTab).toHaveAttribute("aria-selected", "true");

  await toSide.focus();
  await page.keyboard.press("Enter");
  await expect(sideFiles).toBeFocused();
  await page.keyboard.press("Alt+w");
  await expect(sidePane(page)).toHaveCount(0);
  await expect(filesTab).toBeFocused();
  await snapCurrent(page, "split-focus-returned");
});
