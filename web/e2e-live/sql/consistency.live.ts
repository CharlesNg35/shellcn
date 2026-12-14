import { docker, targetContainer } from "../docker";
import {
  expandTree,
  expect,
  expectRow,
  grid,
  openTreeItem,
  test,
} from "../smoke";
import { shots, detailHeader } from "../consistency-helpers";

for (const protocol of ["postgresql", "mysql"] as const) {
  test(`${protocol}: table header shows rename and a danger zone menu`, async ({
    page,
    connectLive,
  }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await connectLive(protocol);
    await expandTree(
      page,
      protocol === "postgresql"
        ? ["Databases", "shop", "public"]
        : ["Databases", "shop"],
    );
    await openTreeItem(page, "customers");
    await expectRow(page, "user1@example.test");
    const header = detailHeader(page);
    const labels = await header
      .getByRole("button")
      .evaluateAll((els) => els.map((el) => el.getAttribute("aria-label")));
    expect(labels).toEqual(["Rename table", "Danger zone"]);
    await expect(
      header.getByRole("button", { name: "Danger zone" }),
    ).toHaveAttribute("data-p-severity", "danger");
    await header.getByRole("button", { name: "Danger zone" }).click();
    await expect(
      page.getByRole("menuitem", { name: "Drop table" }),
    ).toBeVisible();
    await shots(page, `${protocol}-table-header`);
    await page.keyboard.press("Escape");
  });
}

test("postgresql grid shows old and epoch dates as stored", async ({
  page,
  connectLive,
  sqlTables,
}) => {
  const psql = (sql: string) =>
    docker(
      "exec",
      targetContainer("postgres"),
      "psql",
      "-U",
      "postgres",
      "-d",
      "shop",
      "-tAc",
      sql,
    );
  sqlTables("postgres", "live_dates");
  psql(
    "DROP TABLE IF EXISTS live_dates; CREATE TABLE live_dates (id int PRIMARY KEY, born date, seen timestamptz, first date); INSERT INTO live_dates VALUES (1, '1965-04-02', '1970-01-01 00:00:00+00', '0001-01-01')",
  );
  await page.setViewportSize({ width: 1280, height: 900 });
  await connectLive("postgresql");
  await expandTree(page, ["Databases", "shop", "public"]);
  await openTreeItem(page, "live_dates");
  const cells = grid(page).getByRole("row").nth(1).getByRole("gridcell");
  await expect(cells.filter({ hasText: "1965-04-02" })).toHaveCount(1, {
    timeout: 20_000,
  });
  await expect(cells.filter({ hasText: "0001-01-01" })).toHaveCount(1);
  await expect(cells.filter({ hasText: /1969|1970/ })).toHaveCount(1);
  await expect(cells.filter({ hasText: /^—$/ })).toHaveCount(0);
  await shots(page, "postgresql-old-dates");
});
