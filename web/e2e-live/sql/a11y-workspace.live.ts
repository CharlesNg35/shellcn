import { AxeBuilder } from "@axe-core/playwright";
import { expectNoA11yIssues } from "../a11y";
import { fieldControl } from "../fixtures";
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
  await page.keyboard.press("ControlOrMeta+Enter");
  const railed = main(page).locator(".cm-line.cm-shellcn-executed-line");
  await expect(railed).toHaveCount(2, { timeout: 20_000 });
  await sql.locator(".cm-line").nth(3).click();
  await expect(railed).toHaveCount(2);
  for (const line of await railed.all()) {
    expect(await line.evaluate((el) => getComputedStyle(el).boxShadow)).toMatch(
      /inset/,
    );
  }
  await main(page).screenshot({
    path: testInfo.outputPath("executed-light.png"),
  });
});

test("Escape closes only the open suggestions list, and the discard confirm offers Keep editing first", async ({
  page,
  connectLive,
}, testInfo) => {
  await connectLive("postgresql-writable");
  await expandTree(page, ["Databases", "shop"]);
  await openTreeItem(page, "public");
  await main(page).getByRole("tab", { name: "Tables" }).click();
  const dialog = page.getByRole("dialog", { name: "Create table" });
  await expect(async () => {
    await main(page).getByRole("button", { name: "Create table" }).click();
    await expect(dialog).toBeVisible({ timeout: 2_000 });
  }).toPass({ timeout: 20_000 });
  const name = await fieldControl(dialog, "columns[0].name");
  await name.fill("kept");
  const type = await fieldControl(dialog, "columns[0].type");
  await dialog
    .getByRole("button", { name: /^Show suggestions for Type/ })
    .first()
    .click();
  await expect(page.getByRole("listbox")).toBeVisible();
  await expect(type).toHaveAttribute("aria-expanded", "true");
  await type.focus();

  await page.keyboard.press("Escape");
  await expect(page.getByRole("listbox")).toBeHidden();
  await expect(dialog).toBeVisible();
  await expect(page.getByText("Discard this action?")).toBeHidden();
  await page.screenshot({ path: testInfo.outputPath("list-closed.png") });

  await page.keyboard.press("Escape");
  const keep = page.getByRole("button", { name: "Keep editing" });
  await expect(keep).toBeFocused();
  await page.screenshot({ path: testInfo.outputPath("discard-confirm.png") });
  await expectNoA11yIssues(page, "discard confirm over create table");

  await page.keyboard.press("Enter");
  await expect(page.getByText("Discard this action?")).toBeHidden();
  await expect(dialog).toBeVisible();
  await expect(name).toHaveValue("kept");

  await name.focus();
  await page.keyboard.press("Escape");
  await expect(keep).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(page.getByText("Discard this action?")).toBeHidden();
  await expect(dialog).toBeVisible();
  await expect(name).toHaveValue("kept");
});

test("the resource tree is named from its connection and Right opens, then enters, a lazy node", async ({
  page,
  connectLive,
}) => {
  const conn = await connectLive("postgresql");
  const tree = main(page).getByRole("tree", {
    name: `Resources, ${conn.name}`,
    exact: true,
  });
  await expect(tree).toBeVisible({ timeout: 20_000 });
  const databases = tree.getByRole("treeitem", {
    name: "Databases",
    exact: true,
  });
  await expect(databases).toHaveAttribute("aria-expanded", "false", {
    timeout: 20_000,
  });

  await databases.focus();
  await page.keyboard.press("ArrowRight");
  await expect(databases).toHaveAttribute("aria-expanded", "true", {
    timeout: 20_000,
  });
  await expect(databases).toBeFocused();
  const firstChild = databases.getByRole("group").getByRole("treeitem").first();
  await expect(firstChild).toBeVisible({ timeout: 20_000 });

  await page.keyboard.press("ArrowRight");
  await expect(firstChild).toBeFocused();
  await expect(firstChild).toHaveAttribute("tabindex", "0");

  await page.keyboard.press("ArrowLeft");
  await expect(databases).toBeFocused();

  const { violations } = await new AxeBuilder({ page })
    .include('[role="tree"]')
    .analyze();
  expect(
    violations
      .filter((v) => v.impact === "serious" || v.impact === "critical")
      .map((v) => v.id),
  ).toEqual([]);
});

test("the command palette still closes on Escape, with results shown and with none", async ({
  page,
}) => {
  await page.goto("/");
  const palette = page.locator('[data-test="command-palette"]');
  const search = palette.getByRole("combobox", { name: /^Search connections/ });
  for (const query of ["settings", "zzzz-no-match"]) {
    await expect(async () => {
      await page.keyboard.press("Control+k");
      await expect(palette).toBeVisible({ timeout: 2_000 });
    }).toPass({ timeout: 20_000 });
    await search.fill(query);
    await expect(search).toHaveAttribute(
      "aria-expanded",
      query === "settings" ? "true" : "false",
    );
    await page.keyboard.press("Escape");
    await expect(palette).toBeHidden();
  }
});
