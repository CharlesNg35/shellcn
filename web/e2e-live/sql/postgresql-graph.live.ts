import { statSync } from "node:fs";
import type { Page } from "@playwright/test";
import { expandTree, expect, main, test } from "../smoke";

async function openRelationships(page: Page, db: string): Promise<void> {
  await expandTree(page, ["Databases"]);
  await main(page)
    .getByRole("treeitem", { name: db, exact: true })
    .first()
    .getByText(db, { exact: true })
    .first()
    .click();
  await main(page)
    .getByRole("tab", { name: /Relationships/ })
    .click();
  await expect(main(page).locator(".vue-flow__node").first()).toBeVisible({
    timeout: 60_000,
  });
}

function counts(page: Page) {
  return main(page).locator(`[data-test="graph-counts"]`);
}

async function findNode(page: Page, query: string, label: string) {
  await main(page).getByRole("combobox", { name: "Find node" }).fill(query);
  await page.getByRole("option").filter({ hasText: label }).first().click();
}

test("postgresql ER diagram: capped first paint, laid out, searchable", async ({
  page,
  connectLive,
}) => {
  await connectLive("postgresql");
  await openRelationships(page, "shop");

  await expect(main(page).locator(`[data-test="graph-cap"]`)).toContainText(
    "Showing 150 of 169 nodes",
  );
  await expect(counts(page)).toContainText("150 of 169 nodes");

  // Too large to fit legibly, so it opens on the most connected table at a
  // readable zoom; fitting it shows the whole layout.
  const zoom = await main(page)
    .locator(".vue-flow__viewport")
    .evaluate((v) => new DOMMatrix(getComputedStyle(v).transform).a);
  expect(zoom).toBeGreaterThanOrEqual(0.75);
  await main(page).getByRole("button", { name: "Fit View" }).click();
  await expect
    .poll(() => main(page).locator(".vue-flow__node").count())
    .toBeGreaterThan(100);

  const transforms = await main(page)
    .locator(".vue-flow__node")
    .evaluateAll((nodes) =>
      nodes.map((n) => (n as HTMLElement).style.transform),
    );
  expect(new Set(transforms).size).toBeGreaterThan(100);

  await findNode(page, "orders", "public.orders");
  const orders = main(page).locator('.vue-flow__node[data-id="public.orders"]');
  await expect(orders).toBeFocused();
  await expect(orders.locator(".record-pk")).toBeVisible();
  await expect(
    orders.locator('.vue-flow__handle[data-handleid="out:customer_id"]'),
  ).toHaveCount(1);
  const details = main(page).getByRole("region", { name: "Node details" });
  await expect(details).toContainText("public.customers");
  await expect(details).toContainText("customer_id → id");

  await details.getByRole("button", { name: /public\.customers/ }).click();
  await expect(
    main(page).locator('.vue-flow__node[data-id="public.customers"]'),
  ).toBeFocused();
  await page.keyboard.press("Escape");

  await main(page).getByRole("button", { name: "sibling_id" }).click();
  await expect(counts(page)).toContainText("122 edges");
  await main(page).getByRole("button", { name: "sibling_id" }).click();
  await expect(counts(page)).toContainText("161 edges");

  await main(page).getByRole("button", { name: "Show all 169" }).click();
  await expect(counts(page)).toContainText("169 nodes");
  await expect(main(page).locator(`[data-test="graph-cap"]`)).toHaveCount(0);

  await main(page).getByRole("button", { name: "List", exact: true }).click();
  await expect(
    main(page)
      .getByRole("row")
      .filter({ hasText: "analytics.revenue_by_country" }),
  ).toBeVisible();
  await findNode(page, "shipment_ev", "erd.shipment_events");
  await expect(details).toContainText("erd.shipments");
  await expect(details).toContainText("region, seq");
  await main(page)
    .getByRole("button", { name: "Diagram", exact: true })
    .click();
  await expect(main(page).locator(".vue-flow__node").first()).toBeVisible();

  const download = page.waitForEvent("download");
  await main(page).getByRole("button", { name: "Export graph" }).click();
  await page.getByRole("menuitem", { name: "PNG" }).click();
  const file = await download;
  expect(file.suggestedFilename()).toBe("shop.png");
  const path = await file.path();
  expect(statSync(path).size).toBeGreaterThan(100_000);
});

test("postgresql ER diagram: keyboard selects nodes", async ({
  page,
  connectLive,
}) => {
  await connectLive("postgresql");
  await openRelationships(page, "shop");
  await findNode(page, "customers", "public.customers");
  const node = main(page).locator(
    '.vue-flow__node[data-id="public.customers"]',
  );
  await expect(node).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(
    main(page).getByRole("region", { name: "Node details" }),
  ).toHaveCount(0);
  await node.focus();
  await page.keyboard.press("Enter");
  await expect(
    main(page).getByRole("region", { name: "Node details" }),
  ).toContainText("public.customers");
});

test("postgresql ER diagram: one tab stop, arrow navigation, zoom keys and a focus ring", async ({
  page,
  connectLive,
}, testInfo) => {
  await connectLive("postgresql");
  await openRelationships(page, "shop");
  const stops = main(page).locator('.vue-flow__node[tabindex="0"]');
  await expect(stops).toHaveCount(1);
  const scale = () =>
    main(page)
      .locator(".vue-flow__viewport")
      .evaluate((v) => new DOMMatrix(getComputedStyle(v).transform).a);
  const focusedId = () =>
    page.evaluate(() => document.activeElement?.getAttribute("data-id"));

  await page.keyboard.press("Shift");
  await stops.focus();
  const first = await focusedId();
  expect(first).toBeTruthy();
  await expect(main(page).locator(".vue-flow__node:focus-visible")).toHaveCSS(
    "outline-style",
    "solid",
  );

  for (const key of ["ArrowRight", "ArrowDown", "ArrowLeft"]) {
    const before = await focusedId();
    await page.keyboard.press(key);
    await expect.poll(focusedId).not.toBe(before);
  }
  const current = await focusedId();
  await expect(stops).toHaveCount(1);
  await expect(stops).toHaveAttribute("data-id", current!);

  await page.keyboard.press("Enter");
  await expect(
    main(page).getByRole("region", { name: "Node details" }),
  ).toContainText(current!);

  for (const theme of ["light", "dark"]) {
    await page.evaluate(
      (dark) => document.documentElement.classList.toggle("dark", dark),
      theme === "dark",
    );
    await main(page).locator(`.vue-flow__node[data-id="${current}"]`).focus();
    await main(page).screenshot({
      path: testInfo.outputPath(`graph-keyboard.${theme}.png`),
    });
  }
  await page.evaluate(() => document.documentElement.classList.remove("dark"));

  const start = await scale();
  await page.keyboard.press("+");
  await expect.poll(scale).toBeGreaterThan(start);
  const zoomed = await scale();
  await page.keyboard.press("-");
  await expect.poll(scale).toBeLessThan(zoomed);
  await page.keyboard.press("0");
  await expect.poll(scale).toBeLessThan(0.3);
});
