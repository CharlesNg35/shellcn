import { live } from "../env";
import { snap } from "../snap";
import { createConnection, expect, test, uniqueName } from "../fixtures";
import {
  main,
  editor,
  runButton,
  openConsole,
  write,
  grid,
} from "../console-helpers";

test.describe.configure({ mode: "serial" });

const mongo = live.targets.mongo;
const mongoName = uniqueName("live-mongo-console");

test.beforeAll(async ({ browser }) => {
  const page = await browser.newPage();
  await createConnection(page, "MongoDB", mongoName, {
    host: mongo.host,
    port: mongo.port,
    database: mongo.database,
    username: mongo.user,
    password: mongo.password,
  });
  await page.close();
});

test.describe("MongoDB shell", () => {
  test("runs mongosh statements at the cursor", async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await openConsole(
      page,
      mongoName,
      ["Databases", "shop"],
      "Console",
      "MongoDB shell editor",
    );
    await write(
      page,
      "db.edge_types.countDocuments({});\ndb.edge_types.find({}).sort({ _id: 1 }).limit(2)",
      "MongoDB shell editor",
    );
    await page.keyboard.press("ControlOrMeta+End");
    await page.keyboard.press("ControlOrMeta+Enter");
    await expect(grid(page).locator("tbody tr")).toHaveCount(2);

    await write(
      page,
      "db.edge_types.find({ a: nope })",
      "MongoDB shell editor",
    );
    await page.keyboard.press("ControlOrMeta+Enter");
    const pane = main(page).locator('[data-test="query-error-pane"]');
    await expect(pane).toBeVisible();
    await expect(pane).not.toContainText("invalid input:");
    await snap(page, "mongo-shell");
  });

  // Regression: a deeply nested literal once overflowed the server's stack
  // and took the whole process down. The connection is read-only (the
  // default), so any user with access could do it.
  test("refuses deep nesting, oversized messages and server-side JS without falling over", async ({
    page,
  }) => {
    test.setTimeout(180_000);
    await openConsole(
      page,
      mongoName,
      ["Databases", "shop"],
      "Console",
      "MongoDB shell editor",
    );
    const pane = main(page).locator('[data-test="query-error-pane"]');
    // A multi-megabyte line wraps far past the viewport, so the editor is
    // focused rather than clicked.
    const replace = async (text: string) => {
      await editor(page, "MongoDB shell editor").focus();
      await page.keyboard.press("ControlOrMeta+a");
      await page.keyboard.insertText(text);
    };
    const alive = async () => {
      await replace("db.edge_types.countDocuments({})");
      await page.keyboard.press("ControlOrMeta+Enter");
      // countDocuments answers with the command's n and ok fields.
      await expect(grid(page).locator("tbody tr")).toHaveCount(2);
      await expect(pane).toBeHidden();
    };

    await replace(`db.x.find({ a: ${"[".repeat(2_000_000)} })`);
    await page.keyboard.press("ControlOrMeta+Enter");
    await expect(pane).toContainText("nest deeper than 100 levels", {
      timeout: 60_000,
    });
    await alive();

    await replace('db.edge_types.find({ $where: "sleep(100) || true" })');
    await page.keyboard.press("ControlOrMeta+Enter");
    await expect(pane).toContainText("server-side JavaScript");

    await replace(`db.x.find({ a: "${"x".repeat(5 * 1024 * 1024)}" })`);
    await page.keyboard.press("ControlOrMeta+Enter");
    await expect(pane).toContainText("connection to the database was lost", {
      timeout: 60_000,
    });
    const reconnect = main(page).getByRole("button", { name: "Reconnect" });
    if (await reconnect.isVisible()) await reconnect.click();
    await expect(runButton(page, "Run")).toBeEnabled({ timeout: 30_000 });
    await alive();
  });
});
