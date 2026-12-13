import { expect, grid, main, openTreeItem, test } from "../smoke";
import { snap } from "../snap";
import {
  enableShellIntegration,
  typeInTerminal,
  waitConnected,
  watchHookFrames,
} from "../terminal-helpers";

test("a container exec shell gets the folder hook and its Files tab can follow", async ({
  page,
  connectLive,
}) => {
  await enableShellIntegration(page);
  const hookFrames = watchHookFrames(page);
  await connectLive("docker");
  await openTreeItem(page, "Containers");
  await grid(page)
    .getByRole("row")
    .filter({ hasText: "live-idle" })
    .first()
    .getByRole("gridcell")
    .nth(1)
    .click();
  await main(page).getByRole("tab", { name: "Exec" }).click();
  await waitConnected(page);
  await expect.poll(hookFrames, { timeout: 10_000 }).toBe(1);

  await typeInTerminal(page, "cd /etc");
  await main(page).getByRole("tab", { name: "Files" }).click();
  const follow = main(page).locator('[data-test="follow-shell"]');
  await follow.click();
  await expect(follow).toHaveAttribute("aria-pressed", "true");
  await expect(
    main(page)
      .getByRole("navigation", { name: "Breadcrumb" })
      .locator('[aria-current="page"]'),
  ).toHaveText("etc");
  await snap(page, "exec-files-following");
});
