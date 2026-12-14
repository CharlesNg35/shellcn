import { expectNoA11yIssues } from "../a11y";
import { liveShot } from "../screens";
import { expandTree, expect, main, openTreeItem, test } from "../smoke";

test("a skip link takes the keyboard past the query editor to its results", async ({
  page,
  connectLive,
}) => {
  await connectLive("postgresql");
  await expandTree(page, ["Databases"]);
  await openTreeItem(page, "shop");
  await main(page).getByRole("tab", { name: "SQL", exact: true }).click();
  const sql = main(page).getByRole("textbox", { name: "SQL editor" });
  await sql.click();
  await page.keyboard.insertText("SELECT 1 AS one;");
  await page.keyboard.press("ControlOrMeta+Enter");
  const results = main(page).getByRole("region", { name: /results$/ });
  await expect(results).toContainText("one", { timeout: 20_000 });

  const skip = main(page).getByRole("button", { name: "Skip to results" });
  // It comes right before the editor in the tab order, and shows on focus.
  expect(
    await skip.evaluate((el) => {
      const editor = document.querySelector('[data-test="query-editor-pane"]');
      return Boolean(
        editor &&
        el.compareDocumentPosition(editor) & Node.DOCUMENT_POSITION_FOLLOWING,
      );
    }),
  ).toBe(true);
  const show = async () => {
    await skip.focus();
    await expect(skip).toBeVisible();
  };
  await show();
  await expect(skip).toBeInViewport();
  await liveShot(page, "query-skip-link", show);
  await expectNoA11yIssues(page, "query editor with the skip link shown", {
    include: '[data-test="query-panel"]',
  });

  await skip.focus();
  await page.keyboard.press("Enter");
  await expect(results).toBeFocused();
  await page.keyboard.press("Tab");
  await expect(page.locator(":focus")).not.toHaveAttribute(
    "data-test",
    "skip-to-results",
  );
});
