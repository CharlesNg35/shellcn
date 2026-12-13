import { AxeBuilder } from "@axe-core/playwright";
import { expectNoA11yIssues } from "../a11y";
import {
  expandTree,
  expect,
  expectRow,
  main,
  openTreeItem,
  test,
} from "../smoke";

test("a database workspace with its resource tree, and a table has no serious axe issues", async ({
  page,
  connectLive,
}) => {
  await connectLive("postgresql");
  await expandTree(page, ["Databases"]);
  await openTreeItem(page, "shop");
  await expect(main(page).getByRole("tab").first()).toBeVisible({
    timeout: 30_000,
  });
  await expectNoA11yIssues(page, "postgresql database");

  await expandTree(page, ["shop", "public"]);
  await openTreeItem(page, "customers");
  await expectRow(page, "user1@example.test");
  await expectNoA11yIssues(page, "postgresql table");
});

test("an expanded resource tree names each item from its own row", async ({
  page,
  connectLive,
}) => {
  await connectLive("postgresql");
  await expandTree(page, ["Databases", "shop"]);
  for (const dark of [false, true]) {
    await page.evaluate(
      (d) => document.documentElement.classList.toggle("dark", d),
      dark,
    );
    const { violations } = await new AxeBuilder({ page })
      .include('[role="tree"]')
      .withRules(["label-content-name-mismatch"])
      .analyze();
    expect(violations.flatMap((v) => v.nodes.map((n) => n.target))).toEqual([]);
  }
});

test("a run statement keeps its rail after the cursor moves away", async ({
  page,
  connectLive,
}, testInfo) => {
  await connectLive("postgresql");
  await expandTree(page, ["Databases"]);
  await openTreeItem(page, "shop");
  await main(page).getByRole("tab", { name: "SQL", exact: true }).click();
  const sql = main(page).getByRole("textbox", { name: "SQL editor" });
  await sql.click();
  await page.keyboard.press("ControlOrMeta+a");
  await page.keyboard.insertText("SELECT 1;\nSELECT\n  2;\nSELECT 3;");
  await page.keyboard.press("Escape");
  await sql.locator(".cm-line").nth(2).click();
  await main(page)
    .getByRole("button", { name: "Run query", exact: true })
    .click();
  const railed = main(page).locator(".cm-line.cm-shellcn-executed-line");
  await expect(railed).toHaveCount(2, { timeout: 20_000 });
  await sql.locator(".cm-line").nth(3).click();
  await expect(railed).toHaveCount(2);
  for (const line of await railed.all()) {
    expect(await line.evaluate((el) => getComputedStyle(el).boxShadow)).toMatch(
      /inset/,
    );
  }
  await testInfo.attach("executed-light", {
    body: await main(page).screenshot(),
    contentType: "image/png",
  });
});
