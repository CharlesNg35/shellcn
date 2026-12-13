import type { Page } from "@playwright/test";
import {
  expandTree,
  expect,
  expectRow,
  grid,
  main,
  openTreeItem,
  test,
} from "../smoke";
import { measureHeap, megabytes } from "../heap";
import { startPerf } from "../perf";

function report(name: string, value: unknown): void {
  test
    .info()
    .annotations.push({ type: name, description: JSON.stringify(value) });
  console.log(`[perf] ${name}: ${JSON.stringify(value)}`);
}

// Scrolls the grid's scroller in steps, one per frame pair, both axes.
async function scrollGrid(page: Page, axis: "x" | "y"): Promise<void> {
  await page.evaluate(async (axis) => {
    const root =
      document.querySelector('[data-test="data-grid"]') ??
      document.querySelector("main");
    const last = (sel: string) =>
      [...(root?.querySelectorAll<HTMLElement>(sel) ?? [])].at(-1);
    const el =
      last('[data-pc-name="virtualscroller"]') ??
      last('[data-pc-section="tablecontainer"]');
    if (!el) throw new Error("no scroller");
    const max =
      axis === "y"
        ? el.scrollHeight - el.clientHeight
        : el.scrollWidth - el.clientWidth;
    const steps = 60;
    for (let i = 1; i <= steps; i++) {
      const to = (max * i) / steps;
      if (axis === "y") el.scrollTop = to;
      else el.scrollLeft = to;
      await new Promise((r) =>
        requestAnimationFrame(() => requestAnimationFrame(r)),
      );
    }
  }, axis);
}

// Returns the time from choosing a page size to the rows being painted, or
// null when the paginator does not offer that size.
async function setPageSize(page: Page, size: number): Promise<number | null> {
  const dropdown = main(page)
    .locator('[data-pc-name="pcrowperpagedropdown"]')
    .last();
  await dropdown.click();
  const option = page.getByRole("option", { name: String(size), exact: true });
  if (!(await option.count())) {
    await page.keyboard.press("Escape");
    return null;
  }
  const start = Date.now();
  await option.click();
  await expect(
    main(page)
      .getByText(new RegExp(`^1(–| to )${size}\\b`))
      .last(),
  ).toContainText(new RegExp(`1(–| to )${size}\\b`));
  await page.evaluate(
    () => new Promise((r) => requestAnimationFrame(() => setTimeout(r))),
  );
  return Date.now() - start;
}

test("data grid perf: 1k-row page, 150-column table and heap across 20 tables", async ({
  page,
  connectLive,
}) => {
  test.setTimeout(300_000);
  await page.setViewportSize({ width: 1920, height: 1080 });
  await connectLive("postgresql");
  await expandTree(page, ["Databases", "shop", "public"]);
  await openTreeItem(page, "customers");
  await expectRow(page, "user1@example.test");

  let stop: () => Promise<unknown>;
  for (const size of [250, 1000]) {
    const ms = await setPageSize(page, size);
    if (ms === null) {
      report(`customers-${size}`, "not offered");
      continue;
    }
    report(`customers-${size}-load-ms`, ms);
    report(
      `customers-${size}-rendered-rows`,
      await grid(page).locator("tbody tr").count(),
    );
    stop = await startPerf(page);
    await scrollGrid(page, "y");
    report(`customers-${size}-scroll`, await stop());
  }
  await setPageSize(page, 50);

  const t0 = Date.now();
  await openTreeItem(page, "wide_table");
  await expectRow(page, "value 1");
  report("wide-open-ms", Date.now() - t0);
  report("wide-rendered-cells", await grid(page).locator("tbody td").count());
  stop = await startPerf(page);
  await scrollGrid(page, "x");
  await scrollGrid(page, "y");
  report("wide-scroll", await stop());

  const tables = [
    "customers",
    "orders",
    "edge_types",
    "wide_table",
    "empty_table",
  ];
  await openTreeItem(page, "empty_table");
  await expect(main(page).getByText("No rows.").first()).toBeVisible();
  const before = await measureHeap(page);
  for (let i = 0; i < 20; i++) {
    await openTreeItem(page, tables[i % tables.length]);
    await grid(page).locator("tbody tr").first().waitFor();
  }
  await openTreeItem(page, "empty_table");
  await expect(main(page).getByText("No rows.").first()).toBeVisible();
  const after = await measureHeap(page);
  report("heap-mb", {
    before: megabytes(before.usedBytes),
    after: megabytes(after.usedBytes),
  });
  expect(after.usedBytes - before.usedBytes).toBeLessThan(15 * 1024 * 1024);
});
