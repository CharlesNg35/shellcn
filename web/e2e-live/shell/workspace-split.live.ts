import { snap } from "../snap";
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

test("split: Files opens beside the terminal, survives a reload, takes focus by key and moves to the dock", async ({
  page,
  connectLive,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await connectLive("ssh");
  await waitForPrompt(page);
  const marker = `split-file-${Date.now().toString(36)}`;
  await typeInTerminal(page, `touch ~/${marker} && echo split-$((6*7))`);
  await terminalShows(page, "split-42");

  const filesTab = main(page).getByRole("tab", { name: "Files" });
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
  const bottom = page.locator('[data-test="dock-bottom"]');
  await expect(bottom.getByText(marker, { exact: true })).toBeVisible();
  await snap(page, "split-moved-to-dock");
});
