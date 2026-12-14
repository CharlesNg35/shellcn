import { selectConnection } from "../fixtures";
import { snap, snapCurrent } from "../snap";
import { expect, main, test } from "../smoke";

test.use({ video: "on" });

test("a container engine lands on its overview", async ({
  page,
  connectLive,
}) => {
  await connectLive("docker");
  const tabs = main(page).getByRole("group", { name: "Open views" });
  await expect(tabs.locator('[aria-current="page"]')).toContainText("Overview");
  await expect(
    main(page).getByText("Select an item from the tree."),
  ).toHaveCount(0);
  await snap(page, "docker-landing");
});

test("a palette action runs once and never replays when the workspace comes back", async ({
  page,
  connectLive,
}) => {
  test.setTimeout(180_000);
  const conn = await connectLive("docker");
  const shellDialog = page
    .getByRole("dialog")
    .filter({ hasText: "Docker Shell" })
    .filter({ hasNot: page.locator('[data-test="command-palette"]') });

  await page.keyboard.press("ControlOrMeta+k");
  const palette = page.locator('[data-test="command-palette"]');
  await expect(palette).toBeVisible();
  await page.keyboard.insertText("Docker Shell");
  await page.keyboard.press("Enter");
  await expect(shellDialog).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(shellDialog).toBeHidden();

  await main(page).getByRole("button", { name: "Disconnect" }).click();
  await expect(
    main(page).getByRole("button", { name: "Connect", exact: true }),
  ).toBeVisible({ timeout: 30_000 });
  await page.getByRole("link", { name: "Settings", exact: true }).click();
  await expect(page).toHaveURL(/\/settings/);

  await selectConnection(page, conn.name, { goto: false });
  await main(page)
    .getByRole("button", { name: "Connect", exact: true })
    .click();
  await expect(
    main(page).getByRole("button", { name: "Disconnect" }),
  ).toBeVisible({ timeout: 30_000 });
  await page.waitForTimeout(1500);
  await expect(shellDialog).toHaveCount(0);
  await snapCurrent(page, "palette-action-not-replayed");
});
