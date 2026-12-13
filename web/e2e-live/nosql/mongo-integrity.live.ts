import type { Page } from "@playwright/test";
import { docker, targetContainer } from "../docker";
import { live } from "../env";
import { snapOverlay } from "../snap";
import {
  createConnection,
  expect,
  openConnection,
  test,
  uniqueName,
} from "../fixtures";

test.describe.configure({ mode: "serial" });

const mongo = live.targets.mongo;
const readOnly = uniqueName("live-mongo-ro");
const writable = uniqueName("live-mongo-rw");
const LABEL = "  leading and trailing  ";

function mongosh(script: string): string {
  return docker(
    "exec",
    targetContainer("mongo"),
    "mongosh",
    "--quiet",
    "-u",
    mongo.user,
    "-p",
    mongo.password,
    "--authenticationDatabase",
    "admin",
    mongo.database,
    "--eval",
    script,
  ).trim();
}

async function openCollection(page: Page, connection: string, name: string) {
  await openConnection(page, connection);
  const tree = page.getByRole("tree");
  for (const label of ["Databases", "shop"]) {
    const item = tree.getByRole("treeitem", { name: label, exact: true });
    await item.first().waitFor();
    if ((await item.first().getAttribute("aria-expanded")) !== "true") {
      await item.first().locator("button").first().click();
    }
  }
  await tree.getByRole("treeitem", { name, exact: true }).first().click();
}

async function runCommand(page: Page, command: string, confirm = false) {
  const main = page.getByRole("main");
  await main.getByRole("tab", { name: "Console" }).click();
  await main.getByRole("textbox", { name: "MongoDB shell editor" }).click();
  await page.keyboard.press("ControlOrMeta+a");
  await page.keyboard.insertText(command);
  await main.getByRole("button", { name: "Run", exact: true }).click();
  if (confirm) {
    const dialog = page.getByRole("dialog", { name: "Confirm execution" });
    await dialog.getByRole("button", { name: "Run", exact: true }).click();
    await expect(dialog).toBeHidden();
  }
}

test.beforeAll(async ({ browser }) => {
  const page = await browser.newPage();
  const base = {
    host: mongo.host,
    port: mongo.port,
    database: mongo.database,
    username: mongo.user,
    password: mongo.password,
  };
  await createConnection(page, "MongoDB", readOnly, base);
  await createConnection(page, "MongoDB", writable, {
    ...base,
    read_only: { toggle: false },
  });
  await page.close();
});

test("user fields named _id, label and ref render as their own columns", async ({
  page,
}) => {
  await openCollection(page, readOnly, "edge_types");
  const grid = page.getByRole("main").getByRole("grid").last();
  for (const key of ["_id", "label", "ref"]) {
    await expect(grid.locator(`th[data-col-head="${key}"]`)).toBeVisible();
  }
  // The document's own ObjectId, not the row's resource identity.
  await expect(
    grid.locator('tr[data-rid] td[data-col="ref"]').first(),
  ).toContainText("64b7f0c2a1b2c3d4e5f60718");
});

test("read-only mode blocks an aggregate that writes with $out", async ({
  page,
}) => {
  await openCollection(page, readOnly, "edge_types");
  await runCommand(
    page,
    '{"aggregate":"edge_types","pipeline":[{"$out":"live_leak"}],"cursor":{}}',
  );
  await expect(page.getByRole("main").getByRole("alert")).toContainText(
    "read-only",
  );
  await runCommand(page, '{"listCollections":1,"filter":{"name":"live_leak"}}');
  // An empty result set has no columns, so the console shows its summary.
  await expect(
    page.getByRole("main").locator('[data-test="query-result-summary"]'),
  ).toContainText("listCollections 0");
});

test("read-only mode refuses server-side JavaScript in the Documents filter", async ({
  page,
  issues,
}) => {
  // Each refused filter is the server's 403.
  issues.allow(/status of 403 \(Forbidden\)/);
  const filter = page.getByRole("main").getByRole("searchbox", {
    name: "Filter rows",
  });
  const refused = page
    .getByRole("main")
    .getByText("read-only mode blocks server-side JavaScript");

  await openCollection(page, readOnly, "customers");
  await expect(
    page.getByRole("main").getByText("customer1@example.test").first(),
  ).toBeVisible();
  for (const js of [
    '{"$where": "sleep(3000) || true"}',
    '{"$expr": {"$function": {"body": "function() { return true }", "args": [], "lang": "js"}}}',
  ]) {
    await filter.fill(js);
    await expect(refused.first()).toBeVisible();
  }
  await filter.fill('{"email": "customer1@example.test"}');
  await expect(
    page.getByRole("main").getByText("customer1@example.test").first(),
  ).toBeVisible();
  await expect(refused).toHaveCount(0);

  await openCollection(page, writable, "customers");
  await filter.fill('{"$where": "this.email == \'customer1@example.test\'"}');
  await expect(
    page.getByRole("main").getByText("customer1@example.test").first(),
  ).toBeVisible();
  await expect(refused).toHaveCount(0);
});

test("a find that leaves a cursor open says it is partial", async ({
  page,
}) => {
  await openCollection(page, readOnly, "orders");
  await runCommand(page, '{"find":"orders"}');
  await expect(
    page.locator('[data-test="query-result-limited"]'),
  ).toContainText("first 101 rows");
});

test("saving a document from the editor keeps every BSON type", async ({
  page,
}) => {
  await openCollection(page, writable, "edge_types");
  const main = page.getByRole("main");
  await main.getByRole("gridcell", { name: "9007199254740993" }).click();
  await main.getByRole("tab", { name: "Editor" }).click();
  const editor = main.getByRole("textbox", { name: "Code editor" });
  await expect(editor).toContainText('"$numberLong": "9007199254740993"');
  await expect(editor).toContainText('"ratio": 5.0');
  await expect(editor).toContainText('"$numberLong": "7"');

  await editor.getByText("trailing", { exact: false }).first().dblclick();
  await page.keyboard.insertText("edited");
  await main.getByRole("button", { name: "Save", exact: true }).click();
  await expect(main.getByText("Saved")).toBeVisible();
  await page
    .getByRole("tree")
    .getByRole("treeitem", { name: "edge_types", exact: true })
    .first()
    .click();

  await runCommand(
    page,
    JSON.stringify({
      aggregate: "edge_types",
      pipeline: [
        { $match: { _id: 1 } },
        {
          $project: {
            _id: 0,
            big: { $type: "$big" },
            small: { $type: "$small" },
            ratio: { $type: "$ratio" },
            count: { $type: "$count" },
            price: { $type: "$price" },
            at: { $type: "$at" },
            ref: { $type: "$ref" },
            exact: { $toString: "$big" },
            text: "$label",
          },
        },
      ],
      cursor: {},
    }),
  );
  const row = main.getByRole("table").last().getByRole("row").nth(1);
  await expect(row).toHaveText(
    /date.*long.*int.*9007199254740993.*decimal.*double.*objectId.*long.*edited/,
  );

  await runCommand(
    page,
    JSON.stringify({
      update: "edge_types",
      updates: [{ q: { _id: 1 }, u: { $set: { label: LABEL } } }],
    }),
    true,
  );
  await expect(
    page.locator('[data-test="query-result-toolbar"]'),
  ).toContainText("update");
});

test("saving over a field someone else added is a conflict", async ({
  page,
  issues,
}) => {
  issues.allow(/status of 409 \(Conflict\)/);
  await openCollection(page, writable, "edge_types");
  const main = page.getByRole("main");
  await main.getByRole("gridcell", { name: "9007199254740993" }).click();
  await main.getByRole("tab", { name: "Editor" }).click();
  const editor = main.getByRole("textbox", { name: "Code editor" });
  await expect(editor).toContainText('"$numberLong": "9007199254740993"');

  mongosh("db.edge_types.updateOne({ _id: 1 }, { $set: { added_live: 1 } })");
  try {
    await editor.getByText("trailing", { exact: false }).first().dblclick();
    await page.keyboard.insertText("mine");
    await main.getByRole("button", { name: "Save", exact: true }).click();
    const conflict = main.locator('[data-test="save-conflict"]');
    await expect(conflict).toContainText("changed on the server");
    expect(
      JSON.parse(
        mongosh(
          "const d = db.edge_types.findOne({ _id: 1 }); print(JSON.stringify([d.added_live, d.label]))",
        ),
      ),
    ).toEqual([1, LABEL]);

    await conflict.getByRole("button", { name: "Reload" }).click();
    await page
      .getByRole("alertdialog")
      .getByRole("button", { name: "Discard changes" })
      .click();
    await expect(conflict).toBeHidden();
    await expect(editor).toContainText('"label": "  leading and trailing  "');
  } finally {
    mongosh(
      "db.edge_types.updateOne({ _id: 1 }, { $unset: { added_live: '' } })",
    );
  }
});

test("drops a database only after its name is typed, and lists no system database to drop", async ({
  page,
}) => {
  const db = `drop_${Date.now().toString(36)}`;
  mongosh(`db.getSiblingDB("${db}").things.insertOne({ a: 1 })`);
  await openConnection(page, writable);
  const tree = page.getByRole("tree");
  const databases = tree.getByRole("treeitem", {
    name: "Databases",
    exact: true,
  });
  await databases.first().waitFor();
  await databases.first().getByText("Databases", { exact: true }).click();
  const main = page.getByRole("main");
  const row = main.getByRole("row").filter({ hasText: db }).first();
  await expect(row).toBeVisible({ timeout: 20_000 });

  // System databases are never listed, so they can't be picked for a drop;
  // the server refuses them anyway.
  for (const system of ["admin", "config", "local"])
    await expect(
      main
        .getByRole("row")
        .filter({ hasText: new RegExp(`^\\s*${system}\\b`) }),
    ).toHaveCount(0);

  await row.click({ button: "right" });
  await page.getByRole("menuitem", { name: "Drop database" }).click();
  const dialog = page.getByRole("dialog", { name: "Drop database" });
  await expect(dialog).toContainText("permanently deleted");
  const run = dialog.getByRole("button", { name: /Drop/ });
  await expect(run).toBeDisabled();
  await dialog.getByRole("textbox").fill(db);
  await snapOverlay(page, "mongo-drop-database-typed");
  await run.click();
  await expect(dialog).toBeHidden();
  await expect(main.getByRole("row").filter({ hasText: db })).toHaveCount(0, {
    timeout: 20_000,
  });
  expect(mongosh(`db.getMongo().getDBNames().includes("${db}")`)).toBe("false");
});
