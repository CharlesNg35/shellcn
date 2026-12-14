import type { Locator, Page } from "@playwright/test";
import { uniqueName } from "../fixtures";
import { docker, targetContainer } from "../docker";
import { snapOverlay } from "../snap";
import {
  expandTree,
  expect,
  grid,
  main,
  openTreeItem,
  sqlClient,
  test,
} from "../smoke";

// The code editor follows the root's dark class however it changes, including
// while a modal covers the theme toggle.
const LIGHT_BG = "rgb(255, 255, 255)";
const DARK_BG = "rgb(2, 6, 23)";

async function expectFollowsTheme(page: Page, editor: Locator, name: string) {
  const body = editor.locator(".cm-editor").first();
  await expect(body).toBeVisible();
  for (const dark of [false, true]) {
    await page.evaluate(
      (on) => document.documentElement.classList.toggle("dark", on),
      dark,
    );
    await expect(body).toHaveCSS("background-color", dark ? DARK_BG : LIGHT_BG);
  }
  await page.evaluate(() => document.documentElement.classList.remove("dark"));
  await snapOverlay(page, name);
}

// Fold markers draw an SVG chevron, never a character the font may lack.
async function expectFoldMarkers(editor: Locator) {
  await expect(editor.locator(".cm-foldGutter")).toHaveText("");
  const markers = editor
    .locator(".cm-foldGutter .cm-shellcn-fold-marker")
    .filter({ visible: true });
  await expect(markers).toHaveCount(4);
  for (const marker of await markers.all()) {
    await expect(marker).toHaveAttribute("aria-label", /^(Fold|Unfold) line$/);
    await expect(marker).toHaveText("");
    const svg = marker.locator("svg");
    await expect(svg).toHaveCount(1);
    const box = await svg.boundingBox();
    expect(box?.width ?? 0).toBeGreaterThan(0);
    expect(box?.height ?? 0).toBeGreaterThan(0);
  }
}

async function runSql(page: Page, sql: string) {
  await main(page).getByRole("tab", { name: "SQL" }).click();
  await main(page).getByRole("textbox", { name: "SQL editor" }).click();
  await page.keyboard.press("ControlOrMeta+a");
  await page.keyboard.insertText(sql);
  await page.keyboard.press("Escape");
}

test("code editor: follows the theme in the JSON cell dialog, JSON results and raw plans", async ({
  page,
  connectLive,
  sqlTables,
}) => {
  const table = uniqueName("editor_theme").replace(/-/g, "_");
  sqlTables("postgres", table);
  docker(
    "exec",
    targetContainer("postgres"),
    ...sqlClient(
      "postgres",
      `CREATE TABLE public.${table} (id int PRIMARY KEY, doc jsonb);
       INSERT INTO public.${table} VALUES (1, '{"a": [1, 2], "b": "text", "c": null}');`,
    ),
  );
  await connectLive("postgresql-writable");
  await expandTree(page, ["Databases", "shop", "public"]);
  await openTreeItem(page, table);

  const cell = grid(page)
    .locator("tbody tr >> nth=0")
    .locator('td[data-col="doc"]');
  await cell.hover();
  await cell.getByRole("button", { name: "Edit JSON" }).click();
  const dialog = page.getByRole("dialog");
  await expectFollowsTheme(page, dialog, "json-cell-dialog");
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();

  await runSql(page, `SELECT * FROM public.${table}`);
  await main(page).getByRole("button", { name: "Run query" }).click();
  await main(page).getByRole("button", { name: "JSON view" }).click();
  await expectFollowsTheme(
    page,
    main(page).locator(".shellcn-codemirror-host").last().locator(".."),
    "query-result-json",
  );
  await expectFoldMarkers(
    main(page).locator(".shellcn-codemirror-host").last(),
  );

  await main(page).getByRole("button", { name: "Explain" }).click();
  await main(page).getByRole("button", { name: "Raw plan" }).click();
  await expectFollowsTheme(
    page,
    main(page).locator(".shellcn-codemirror-host").last().locator(".."),
    "query-plan-raw",
  );
});
