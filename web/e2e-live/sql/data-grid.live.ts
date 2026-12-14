import type { Locator, Page } from "@playwright/test";
import {
  expandTree,
  expect,
  expectRow,
  grid,
  main,
  openTreeItem,
  test,
} from "../smoke";
import { snap, snapCurrent, snapOverlay } from "../snap";

async function openCustomers(page: Page): Promise<void> {
  await expandTree(page, ["Databases", "shop", "public"]);
  await openTreeItem(page, "customers");
  await expectRow(page, "user1@example.test");
}

function cell(page: Page, column: string, row = 0): Locator {
  return grid(page)
    .locator(`tbody tr >> nth=${row}`)
    .locator(`td[data-col="${column}"]`);
}

function header(page: Page, column: string): Locator {
  return grid(page).locator(`thead th[data-col-head="${column}"]`);
}

async function clipboard(page: Page): Promise<string> {
  return page.evaluate(() => navigator.clipboard.readText());
}

test.use({ permissions: ["clipboard-read", "clipboard-write"] });

test("data grid: per-column filter on postgresql narrows rows server-side", async ({
  page,
  connectLive,
}) => {
  await connectLive("postgresql");
  await openCustomers(page);
  await snap(page, "customers");

  const country = header(page, "country");
  await country.hover();
  await country.getByRole("button", { name: "Filter country" }).click();
  const popover = page.locator('[data-test="column-filter-popover"]');
  await expect(popover).toBeVisible();
  await popover.getByRole("combobox").click();
  await page.getByRole("option", { name: "=", exact: true }).click();
  await popover.locator('[data-test="column-filter-value"]').fill("FR");
  await popover.locator('[data-test="column-filter-apply"]').click();

  const chips = main(page).locator('[data-test="active-filters"]');
  await expect(chips).toContainText("country = FR");
  await expect(cell(page, "country", 0)).toHaveText("FR");
  const countries = await grid(page)
    .locator('tbody td[data-col="country"]')
    .allInnerTexts();
  expect(new Set(countries.map((t) => t.trim()))).toEqual(new Set(["FR"]));
  await snap(page, "filtered-by-country");

  await chips.locator('[data-test="remove-filter"]').click();
  await expect(chips).toBeHidden();
  await expect
    .poll(
      async () =>
        new Set(
          await grid(page)
            .locator('tbody td[data-col="country"]')
            .allInnerTexts(),
        ).size,
    )
    .toBeGreaterThan(1);
});

test("data grid: the search and a column filter are marked in the cells", async ({
  page,
  connectLive,
}) => {
  await connectLive("postgresql");
  await openCustomers(page);
  const search = main(page).getByRole("searchbox", { name: "Filter rows" });
  await search.fill("USER2");
  await expect(
    grid(page).locator('tbody td[data-col="email"] mark').first(),
  ).toHaveText("user2");
  await search.fill("");
  await expect(grid(page).locator("tbody mark")).toHaveCount(0);
  const country = header(page, "country");
  await country.hover();
  await country.getByRole("button", { name: "Filter country" }).click();
  const popover = page.locator('[data-test="column-filter-popover"]');
  await popover.getByRole("combobox").click();
  await page.getByRole("option", { name: "=", exact: true }).click();
  await popover.locator('[data-test="column-filter-value"]').fill("FR");
  await popover.locator('[data-test="column-filter-apply"]').click();
  await expect(
    grid(page).locator('tbody td[data-col="country"] mark').first(),
  ).toHaveText("FR");
  await snap(page, "filter-matches-marked");
});

test("data grid: the last row scrolls clear of the more-columns chip", async ({
  page,
  connectLive,
}) => {
  await connectLive("postgresql");
  await openCustomers(page);
  const chip = main(page).locator('[data-test="scroll-hint"]');
  await expect(chip).toBeVisible();
  const overlaps = async (target: Locator) => {
    const a = (await target.boundingBox())!;
    const b = (await chip.boundingBox())!;
    return (
      a.x < b.x + b.width &&
      b.x < a.x + a.width &&
      a.y < b.y + b.height &&
      b.y < a.y + a.height
    );
  };

  // A keyboard jump to the last row stops with its cells above the chip.
  await cell(page, "email", 0).click();
  await page.keyboard.press("Control+ArrowDown");
  const lastRow = grid(page).locator("tbody tr").last();
  await expect(lastRow.locator("td:focus")).toHaveCount(1);
  for (const td of await lastRow.locator("td[data-col]").all()) {
    if (await td.isVisible()) expect(await overlaps(td)).toBe(false);
  }

  // So does scrolling to the very bottom.
  await main(page)
    .locator('[data-test="grid-scroller"]')
    .evaluate((el) => (el.scrollTop = el.scrollHeight));
  for (const td of await lastRow.locator("td[data-col]").all()) {
    if (await td.isVisible()) expect(await overlaps(td)).toBe(false);
  }
  await snap(page, "last-row-clear-of-chip");
});

test("data grid: multi-sort by two columns", async ({ page, connectLive }) => {
  await connectLive("postgresql");
  await openCustomers(page);
  await header(page, "country").click();
  await expect(cell(page, "country", 0)).toHaveText("BR");
  await header(page, "id").click({ modifiers: ["ControlOrMeta"] });
  await header(page, "id").click({ modifiers: ["ControlOrMeta"] });
  await expect(header(page, "country")).toHaveAttribute(
    "aria-sort",
    "ascending",
  );
  await expect(header(page, "id")).toHaveAttribute("aria-sort", "descending");
  const ids = (
    await grid(page).locator('tbody td[data-col="id"]').allInnerTexts()
  )
    .slice(0, 5)
    .map((t) => Number(t.replace(/\D/g, "")));
  expect(ids).toEqual([...ids].sort((a, b) => b - a));
});

test("data grid: copy cells, rows and INSERT statements", async ({
  page,
  connectLive,
}) => {
  await connectLive("postgresql");
  await openCustomers(page);

  await cell(page, "email", 0).click();
  await page.keyboard.press("ControlOrMeta+c");
  await expect.poll(() => clipboard(page)).toBe("user1@example.test");

  await page.keyboard.press("ArrowRight");
  await page.keyboard.press("Shift+ArrowDown");
  await page.keyboard.press("ControlOrMeta+c");
  await expect.poll(() => clipboard(page)).toBe("Customer 1\nCustomer 2");

  await cell(page, "email", 1).click({ button: "right" });
  const menu = page.locator('[data-test="grid-context-menu"]');
  await expect(menu).toBeVisible();
  await snapOverlay(page, "context-menu");
  await menu.getByRole("menuitem", { name: "Copy" }).hover();
  await menu.getByRole("menuitem", { name: "As SQL INSERT" }).click();
  await expect
    .poll(() => clipboard(page))
    .toMatch(
      /^INSERT INTO "public"\."customers" \("id", .*'user2@example\.test'.*, NULL \/\* redacted \*\/\);$/,
    );
});

test("data grid: redacted columns never match, sort or filter", async ({
  page,
  connectLive,
}) => {
  await connectLive("postgresql");
  const first = page.waitForRequest((r) =>
    r.url().includes("/x/postgresql.table.rows"),
  );
  await openCustomers(page);
  const rowsURL = new URL((await first).url());

  // The api_token column is masked, and offers no sort or filter control.
  await expect(cell(page, "api_token", 0)).toHaveText("********");
  await snapCurrent(page, "redacted-column");
  await header(page, "api_token").hover();
  await expect(
    header(page, "api_token").locator('[data-test="column-filter-button"]'),
  ).toHaveCount(0);

  async function status(query: Record<string, string>) {
    const url = new URL(rowsURL);
    for (const [k, v] of Object.entries(query)) url.searchParams.append(k, v);
    const res = await page.request.get(url.toString());
    return { status: res.status(), body: await res.text() };
  }
  // The table alias would be the whole row, redacted columns included.
  const hostile: Record<string, string>[] = [
    { "where.t": "contains:zq-hidden" },
    { sort: "-t" },
    { "where.api_token": "starts:zq" },
    { sort: "api_token" },
    { "where.nope": "eq:1" },
  ];
  for (const query of hostile) {
    const res = await status(query);
    expect(res.status, JSON.stringify(query)).toBe(400);
    expect(res.body).not.toContain("zq-hidden");
  }
  const search = await status({ filter: "zq-hidden-7" });
  expect(search.status).toBe(200);
  expect(JSON.parse(search.body).items).toHaveLength(0);
  const plain = await status({ filter: "user7@example.test" });
  expect(JSON.parse(plain.body).items.length).toBeGreaterThan(0);

  await main(page).getByPlaceholder("Filter…").fill("zq-hidden-7");
  await expect(grid(page).locator("tbody tr[data-rid]")).toHaveCount(0);
});

test("data grid: context menu filters by a cell value and opens the value viewer", async ({
  page,
  connectLive,
}) => {
  await connectLive("postgresql");
  await openCustomers(page);
  await cell(page, "country", 0).click({ button: "right" });
  const menu = page.locator('[data-test="grid-context-menu"]');
  const first = (await cell(page, "country", 0).innerText()).trim();
  await menu
    .getByRole("menuitem", { name: `Filter: country = ${first}` })
    .click();
  await expect(
    main(page).locator('[data-test="active-filters"]'),
  ).toContainText(`country = ${first}`);

  await cell(page, "full_name", 0).click({ button: "right" });
  await menu.getByRole("menuitem", { name: "View row" }).click();
  const viewer = page.locator('[data-test="value-viewer"]');
  await expect(viewer).toBeVisible();
  await expect(viewer).toContainText("email");
  await snapOverlay(page, "row-viewer");
  await page.keyboard.press("Escape");
  await expect(viewer).toBeHidden();
});

test("data grid: column chooser, pin and width persist per table", async ({
  page,
  connectLive,
}) => {
  await connectLive("postgresql");
  await openCustomers(page);
  const chooser = main(page).locator('[data-test="column-chooser"]');
  await chooser.click();
  await page.getByRole("option", { name: "full_name" }).click();
  await page.keyboard.press("Escape");
  await expect(header(page, "full_name")).toHaveCount(0);

  await header(page, "email").hover();
  await header(page, "email")
    .getByRole("button", { name: "Column options for email" })
    .click();
  await page.getByRole("menuitem", { name: "Pin column" }).click();
  await expect(header(page, "email")).toHaveAttribute("data-sticky", "left");

  const handle = header(page, "email").locator(
    '[data-test="column-resize-handle"]',
  );
  const before = (await header(page, "email").boundingBox())!.width;
  await handle.focus();
  await page.keyboard.press("Shift+ArrowRight");
  await expect
    .poll(async () => (await header(page, "email").boundingBox())!.width)
    .toBeGreaterThan(before + 40);

  await openTreeItem(page, "orders");
  await expectRow(page, "pending");
  await openTreeItem(page, "customers");
  await expectRow(page, "user1@example.test");
  await expect(header(page, "full_name")).toHaveCount(0);
  await expect(header(page, "email")).toHaveAttribute("data-sticky", "left");
  expect((await header(page, "email").boundingBox())!.width).toBeGreaterThan(
    before + 40,
  );

  await chooser.click();
  await page.locator('[data-test="column-layout-reset"]').click();
  await page.keyboard.press("Escape");
  await expect(header(page, "full_name")).toHaveCount(1);
});

test("data grid: keyboard only", async ({ page, connectLive }) => {
  await connectLive("postgresql");
  await openCustomers(page);
  const search = main(page).getByRole("searchbox", { name: "Filter rows" });
  await search.focus();
  let reached = false;
  for (let i = 0; i < 40 && !reached; i++) {
    await page.keyboard.press("Tab");
    reached = await page.evaluate(
      () => document.activeElement?.matches("td[data-col]") ?? false,
    );
  }
  expect(reached).toBe(true);
  await page.keyboard.press("ArrowDown");
  await page.keyboard.press("ArrowRight");
  const focused = () =>
    page.evaluate(() => {
      const el = document.activeElement as HTMLElement;
      return `${el.closest("tr")?.rowIndex}:${el.dataset.col}`;
    });
  expect(await focused()).toBe("2:email");
  await snapOverlay(page, "keyboard-focus");
  await page.keyboard.press("Shift+F10");
  const menu = page.locator('[data-test="grid-row-menu"]');
  await expect(menu).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(menu).toBeHidden();
  // The menu returns focus to the cell; Enter edits an editable cell.
  await expect
    .poll(() => page.evaluate(() => document.activeElement?.tagName))
    .toBe("TD");
  await page.keyboard.press("Enter");
  const editor = grid(page).locator('td[data-editing="true"] input');
  await expect(editor).toBeFocused();
  await expect(editor).toHaveValue("user2@example.test");
  await page.keyboard.press("Escape");
  await expect(editor).toHaveCount(0);
});

test("data grid: the header is one tab stop that arrows walk", async ({
  page,
  connectLive,
}) => {
  await connectLive("postgresql");
  await openCustomers(page);
  const active = () =>
    page.evaluate(() => {
      const el = document.activeElement as HTMLElement;
      return {
        head: el.matches("thead th") ? (el.dataset.colHead ?? "select") : "",
        cell: el.matches("td[data-col]") ? el.dataset.col : "",
        label: el.getAttribute("aria-label") ?? "",
      };
    });

  await main(page).getByRole("searchbox", { name: "Filter rows" }).focus();
  let tabs = 0;
  while (!(await active()).head && tabs < 15) {
    await page.keyboard.press("Tab");
    tabs++;
  }
  expect((await active()).head).not.toBe("");
  await snapOverlay(page, "header-tab-stop");
  await page.keyboard.press("Tab");
  expect((await active()).cell).not.toBe("");
  test
    .info()
    .annotations.push({ type: "tabs to the header", description: `${tabs}` });

  await page.keyboard.press("Shift+Tab");
  await page.keyboard.press("Home");
  await page.keyboard.press("ArrowRight");
  const second = (await active()).head;
  expect(second).not.toBe("");
  await page.keyboard.press("ArrowDown");
  expect((await active()).cell).toBe(second);
  await page.keyboard.press("ArrowUp");
  expect((await active()).head).toBe(second);

  await header(page, "email").focus();
  await page.keyboard.press("F2");
  for (let i = 0; i < 4 && !(await active()).label.startsWith("Resize"); i++)
    await page.keyboard.press("ArrowRight");
  expect((await active()).label).toBe("Resize email");
  const width = (await header(page, "email").boundingBox())!.width;
  await page.keyboard.press("Shift+ArrowRight");
  await expect
    .poll(async () => (await header(page, "email").boundingBox())!.width)
    .toBeGreaterThan(width + 40);
  await page.keyboard.press("Escape");
  expect((await active()).head).toBe("email");

  await page.keyboard.press("Shift+F10");
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await expect(
    menu.getByRole("menuitem", { name: "Pin column" }),
  ).toBeVisible();
  await snapOverlay(page, "header-menu-keyboard");
  await page.keyboard.press("Escape");
  await expect(menu).toBeHidden();
  await expect.poll(async () => (await active()).head).toBe("email");

  // A menu opened from the keyboard starts on its first item.
  await page.keyboard.press("Shift+F10");
  await expect(menu).toBeVisible();
  await page.keyboard.press("Enter");
  await expect(header(page, "email")).toHaveAttribute("aria-sort", "ascending");
  await expect.poll(async () => (await active()).head).toBe("email");

  await page.keyboard.press("ArrowDown");
  await page.keyboard.press(" ");
  const row = grid(page).locator("tbody tr[data-rid]").first();
  await expect(row).toHaveAttribute("aria-selected", "true");
  await expect(main(page).locator('[data-test="grid-announcer"]')).toHaveText(
    "Row selected, 1 row selected",
  );
  await expect(grid(page)).toHaveAttribute(
    "aria-description",
    /Space selects a row/,
  );
});

test("data grid: export all rows streams from the server, masked", async ({
  page,
  connectLive,
}) => {
  await connectLive("postgresql");
  await openCustomers(page);

  const done = (format: string) =>
    page
      .getByText(
        new RegExp(
          `^Exported [\\d,]+ rows of \\S*customers\\b.* \\(${format}\\)$`,
        ),
      )
      .first();

  async function exportAll(format: "CSV" | "NDJSON"): Promise<string> {
    await main(page).locator('[data-test="table-export"]').click();
    const menu = page.locator('[data-test="table-export-menu"]');
    await expect(menu.getByText("All rows in this view")).toBeVisible();
    const download = page.waitForEvent("download");
    await menu
      .getByRole("menuitem", { name: `Export all rows as ${format}` })
      .click();
    const file = await download;
    expect(file.suggestedFilename()).toMatch(
      new RegExp(`customers.*\\.${format.toLowerCase()}$`),
    );
    const chunks = await (await file.createReadStream()).toArray();
    await expect(done(format)).toBeVisible();
    return Buffer.concat(chunks).toString("utf8");
  }

  const csv = await exportAll("CSV");
  await snapOverlay(page, "export-done");
  const lines = csv.trim().split("\r\n");
  const columns = lines[0].replace(/^\uFEFF/, "").split(",");
  expect(columns).toContain("api_token");
  expect(lines.length - 1).toBeGreaterThan(50);
  expect(csv).not.toContain("zq-hidden");

  await done("CSV").waitFor({ state: "hidden" });
  const ndjson = await exportAll("NDJSON");
  const rows = ndjson
    .trim()
    .split("\n")
    .map((line) => JSON.parse(line) as Record<string, unknown>);
  expect(rows).toHaveLength(lines.length - 1);
  expect(ndjson).not.toContain("zq-hidden");
  expect(Object.keys(rows[0])).toEqual(columns);
  const masked = (v: unknown) => v === null || /^\*+$/.test(String(v));
  expect(rows.every((r) => masked(r.api_token))).toBe(true);

  await done("NDJSON").waitFor({ state: "hidden" });
  await page.getByRole("link", { name: "Credentials" }).click();
  await page.getByRole("button", { name: /^Notifications/ }).click();
  // Each entry's text starts with its severity for screen readers.
  const bell = page.getByRole("dialog", { name: /^Notifications/ });
  const entry = (format: string) =>
    bell.getByText(
      new RegExp(
        `Exported [\\d,]+ rows of \\S*customers\\b.* \\(${format}\\)$`,
      ),
    );
  await expect(entry("NDJSON")).toBeVisible();
  await expect(entry("CSV")).toBeVisible();
  await snapOverlay(page, "export-bell-after-leaving");
});
