import type { Locator, Page } from "@playwright/test";
import { uniqueName } from "../fixtures";
import { docker, targetContainer } from "../docker";
import { snap, snapOverlay } from "../snap";
import {
  expandTree,
  expect,
  grid,
  main,
  openTreeItem,
  sqlClient,
  test,
} from "../smoke";

// JSON documents keep every digit from the database to the screen, the editor,
// a save and an export; a JSON null reads as a value, SQL NULL as NULL.
const BIG = "9223372036854775809";
const EDITED = "9223372036854775811";
const PG_DOC = `{"big": ${BIG}, "huge": 1e400, "n": null, "list": [null, {"x": null}]}`;
// MySQL refuses numbers a double cannot hold, so its document stops at 2^64.
const MY_DOC = `{"big": ${BIG}, "max": 18446744073709551615, "n": null, "list": [null, {"x": null}]}`;

function seed(engine: "postgres" | "mysql", sql: string): string {
  return docker("exec", targetContainer(engine), ...sqlClient(engine, sql));
}

function docCell(page: Page, row: number, col: string): Locator {
  return grid(page)
    .locator(`tbody tr >> nth=${row}`)
    .locator(`td[data-col="${col}"]`);
}

async function editJson(page: Page, cell: Locator, text?: string) {
  await cell.hover();
  await cell.getByRole("button", { name: "Edit JSON" }).click();
  const dialog = page.getByRole("dialog");
  const editor = dialog.getByRole("textbox", { name: "JSON cell value" });
  await expect(editor).toBeVisible();
  if (text !== undefined) {
    await editor.click();
    await page.keyboard.press("ControlOrMeta+a");
    await page.keyboard.insertText(text);
  }
  return dialog;
}

async function expectGridShowsDocuments(page: Page, col: string) {
  await expect(docCell(page, 0, col)).toContainText(`big: ${BIG}`);
  const jsonNull = docCell(page, 1, col);
  await expect(jsonNull).toHaveText("null");
  await expect(jsonNull.locator(".font-mono")).toHaveCount(1);
  await expect(jsonNull.locator(".italic")).toHaveCount(0);
  await expect(docCell(page, 2, col).locator(".italic")).toHaveText("NULL");
}

async function saveAndClose(dialog: Locator) {
  await dialog.getByRole("button", { name: "Save" }).click();
  await expect(dialog).toBeHidden();
}

function pending(page: Page): Locator {
  return main(page).getByText(/^\d+ unsaved changes?$/);
}

// An edit is staged on the grid; Commit writes it.
async function commit(page: Page) {
  await expect(pending(page)).toHaveText("1 unsaved change");
  await main(page).getByRole("button", { name: "Commit" }).click();
  await expect(pending(page)).toBeHidden();
}

async function exportLoadedCsv(page: Page): Promise<string> {
  await main(page).locator('[data-test="table-export"]').click();
  const menu = page.locator('[data-test="table-export-menu"]');
  const download = page.waitForEvent("download");
  await menu.getByRole("menuitem", { name: /^Export rows .* as CSV$/ }).click();
  const file = await download;
  const chunks = await (await file.createReadStream()).toArray();
  return Buffer.concat(chunks).toString("utf8");
}

test("json cells: PostgreSQL json and jsonb keep every digit", async ({
  page,
  connectLive,
  sqlTables,
}) => {
  const table = uniqueName("json_cells").replace(/-/g, "_");
  sqlTables("postgres", table);
  seed(
    "postgres",
    `CREATE TABLE public.${table} (id int PRIMARY KEY, j json, jb jsonb);
     INSERT INTO public.${table} VALUES (1, '${PG_DOC}', '${PG_DOC}'), (2, 'null', 'null'), (3, NULL, NULL);`,
  );
  await connectLive("postgresql-writable");
  await expandTree(page, ["Databases", "shop", "public"]);
  await openTreeItem(page, table);

  await expectGridShowsDocuments(page, "j");
  await expectGridShowsDocuments(page, "jb");
  await expect(docCell(page, 0, "j")).toContainText("huge: 1e400");
  await snap(page, "pg-json-cells");

  // The editor opens with the stored digits; saving it unchanged writes nothing.
  let dialog = await editJson(page, docCell(page, 0, "j"));
  await expect(dialog).toContainText(`"big": ${BIG}`);
  await expect(dialog).toContainText('"huge": 1e400');
  await snapOverlay(page, "pg-json-editor");
  await saveAndClose(dialog);
  await expect(pending(page)).toBeHidden();
  expect(
    seed("postgres", `SELECT j::text FROM public.${table} WHERE id = 1`),
  ).toContain(PG_DOC);

  dialog = await editJson(
    page,
    docCell(page, 0, "jb"),
    `{"big": ${EDITED}, "n": null}`,
  );
  await saveAndClose(dialog);
  await commit(page);
  expect(
    seed("postgres", `SELECT jb->>'big' FROM public.${table} WHERE id = 1`),
  ).toContain(EDITED);

  const csv = await exportLoadedCsv(page);
  // The loaded rows export in the browser, each document as its exact text.
  expect(csv).toContain(`""big"":${BIG},""huge"":1e400`);
  expect(csv).toMatch(/\r\n2,null,null\r\n3,,(\r\n)?$/);

  await main(page).getByRole("tab", { name: "SQL" }).click();
  await main(page).getByRole("textbox", { name: "SQL editor" }).click();
  await page.keyboard.press("ControlOrMeta+a");
  await page.keyboard.insertText(
    `SELECT id, j FROM public.${table} ORDER BY id`,
  );
  await page.keyboard.press("Escape");
  await main(page).getByRole("button", { name: "Run query" }).click();
  const results = main(page).getByRole("table").last();
  await expect(results).toContainText(`"big":${BIG},"huge":1e400`);
  await expect(
    results.getByRole("cell", { name: "null", exact: true }),
  ).toBeVisible();
  await expect(results.locator('[data-test="query-cell-null"]')).toHaveCount(1);
  await snap(page, "pg-json-console");
});

test("json cells: MySQL JSON keeps every digit", async ({
  page,
  connectLive,
  sqlTables,
}) => {
  const table = uniqueName("json_cells").replace(/-/g, "_");
  sqlTables("mysql", table);
  seed(
    "mysql",
    `CREATE TABLE ${table} (id INT PRIMARY KEY, j JSON); INSERT INTO ${table} VALUES (1, '${MY_DOC}'), (2, 'null'), (3, NULL);`,
  );
  await connectLive("mysql-writable");
  await expandTree(page, ["Databases", "shop"]);
  await openTreeItem(page, table);

  await expectGridShowsDocuments(page, "j");
  await expect(docCell(page, 0, "j")).toContainText(
    "max: 18446744073709551615",
  );
  await snap(page, "mysql-json-cells");

  const dialog = await editJson(
    page,
    docCell(page, 0, "j"),
    `{"big": ${EDITED}, "n": null}`,
  );
  await saveAndClose(dialog);
  await commit(page);
  expect(
    seed(
      "mysql",
      `SELECT CAST(JSON_EXTRACT(j, '$.big') AS CHAR) FROM ${table} WHERE id = 1`,
    ),
  ).toContain(EDITED);
  await expect(docCell(page, 0, "j")).toContainText(`big: ${EDITED}`);
});

async function gridIds(page: Page): Promise<string[]> {
  return grid(page).locator('tbody td[data-col="id"]').allInnerTexts();
}

test("json cells: filter by value matches the document, and sorts agree on both sides", async ({
  page,
  connectLive,
  sqlTables,
}) => {
  const table = uniqueName("json_order").replace(/-/g, "_");
  sqlTables("postgres", table);
  // json keeps the whitespace it was written with; jsonb prints its own.
  seed(
    "postgres",
    `CREATE TABLE public.${table} (id int PRIMARY KEY, j json, jb jsonb);
     INSERT INTO public.${table} VALUES (1, '{"a": 1}', '{"a": 1}'), (2, '{"a":0}', '{"a":0}'), (3, '{"A": 2}', '{"A": 2}'), (4, '[3]', '[3]'),
       (5, '9', '9'), (6, '10', '10'), (7, '100', '100'), (8, '"Abc"', '"Abc"'), (9, 'true', 'true'), (10, 'null', 'null'), (11, NULL, NULL);`,
  );
  await connectLive("postgresql-writable");
  await expandTree(page, ["Databases", "shop", "public"]);
  await openTreeItem(page, table);
  await expect(docCell(page, 10, "jb")).toBeVisible();

  // The grid sends the compact text {"a":1}; jsonb stores {"a": 1}.
  await docCell(page, 0, "jb").click({ button: "right" });
  await page.getByRole("menuitem", { name: /^Filter: jb = / }).click();
  await expect.poll(() => gridIds(page)).toEqual(["1"]);
  await snap(page, "pg-json-filter-by-value");
  await main(page).locator('[data-test="remove-filter"]').click();
  await expect.poll(() => gridIds(page)).toHaveLength(11);

  const server: Record<string, string[]> = {};
  for (const col of ["j", "jb"]) {
    await grid(page).locator(`thead th[data-col-head="${col}"]`).click();
    await expect(
      grid(page).locator(`thead th[data-col-head="${col}"]`),
    ).toHaveAttribute("aria-sort", "ascending");
    await expect.poll(() => gridIds(page)).toHaveLength(11);
    server[col] = await gridIds(page);
  }
  // Scalars sort as text like any document, and SQL NULL comes first.
  expect(server.j).toEqual([
    "11",
    "8",
    "6",
    "7",
    "5",
    "4",
    "10",
    "9",
    "1",
    "3",
    "2",
  ]);
  expect(server.jb).toEqual([
    "11",
    "8",
    "6",
    "7",
    "5",
    "4",
    "10",
    "9",
    "2",
    "1",
    "3",
  ]);

  await main(page).getByRole("tab", { name: "SQL" }).click();
  await main(page).getByRole("textbox", { name: "SQL editor" }).click();
  await page.keyboard.press("ControlOrMeta+a");
  await page.keyboard.insertText(`SELECT id, j, jb FROM public.${table}`);
  await page.keyboard.press("Escape");
  await main(page).getByRole("button", { name: "Run query" }).click();
  const results = main(page).getByRole("table").last();
  await expect(results.locator("tbody tr[aria-rowindex]")).toHaveCount(11);
  for (const [i, col] of ["j", "jb"].entries()) {
    const head = results.locator(`thead th[data-col-index="${i + 1}"]`);
    await head.click();
    if ((await head.getAttribute("aria-sort")) !== "ascending") {
      await head.click();
    }
    await expect(head).toHaveAttribute("aria-sort", "ascending");
    const ids = await results
      .locator("tbody tr[aria-rowindex] td:first-child")
      .allInnerTexts();
    expect(
      ids.map((t) => t.trim()),
      `client sort on ${col}`,
    ).toEqual(server[col]);
  }
  await snap(page, "pg-json-console-sort");
});
