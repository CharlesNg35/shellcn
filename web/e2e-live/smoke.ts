import type { Locator, Page } from "@playwright/test";
import { enrollAgent, removeAgent } from "./agent";
import { docker, targetContainer } from "./docker";
import { live } from "./env";
import { dropStatement, type SqlEngine } from "./sqlTables";
import { liveShot } from "./screens";
import {
  createLiveConnection,
  type LiveConnection,
  type LiveProtocol,
} from "./connections";
import {
  expect,
  openConnection,
  selectConnection,
  test as base,
  type FieldValue,
} from "./fixtures";

export { expect };

// `connectLive` creates a connection through the UI, enrolls an agent when the
// plugin is agent-only, and connects. Agents are removed after the test.
// `sqlTables` registers tables a spec creates in a slot's SQL targets; they are
// dropped after the test whether it passed or not, so no run leaves its tables
// for the next one to page through.
export const test = base.extend<{
  // extra fills further connection settings, e.g. an admin-only one.
  connectLive: (
    protocol: LiveProtocol,
    extra?: Record<string, FieldValue>,
  ) => Promise<LiveConnection>;
  sqlTables: (engine: SqlEngine, ...names: string[]) => void;
}>({
  // Playwright reads a fixture's dependencies from its destructured first
  // argument, so this one, which needs none, must destructure nothing.
  // eslint-disable-next-line no-empty-pattern
  sqlTables: async ({}, use) => {
    const created = new Map<SqlEngine, string[]>();
    await use((engine, ...names) => {
      created.set(engine, [...(created.get(engine) ?? []), ...names]);
    });
    const failures: unknown[] = [];
    for (const [engine, names] of created) {
      try {
        docker(
          "exec",
          targetContainer(engine),
          ...sqlClient(engine, dropStatement(engine, names)),
        );
      } catch (err) {
        failures.push(err);
      }
    }
    if (failures.length)
      throw new AggregateError(failures, "SQL teardown failed");
  },
  connectLive: async ({ page }, use) => {
    const agents: string[] = [];
    await use(async (protocol, extra) => {
      const conn = await createLiveConnection(page, protocol, extra);
      if (conn.agent) {
        await selectConnection(page, conn.name);
        await enrollAgent(page, conn.agent, protocol, (c) => agents.push(c));
      }
      await openConnection(page, conn.name);
      await expect(
        page.getByRole("main").getByRole("button", { name: "Disconnect" }),
      ).toBeVisible({ timeout: 30_000 });
      return conn;
    });
    for (const agent of agents) removeAgent(agent);
  },
});

// sqlClient runs one statement with the engine's own CLI inside its target
// container, against the seeded database the specs use.
export function sqlClient(engine: SqlEngine, sql: string): string[] {
  if (engine === "postgres") {
    const pg = live.targets.postgres;
    return [
      "psql",
      "-v",
      "ON_ERROR_STOP=1",
      "-U",
      pg.user,
      "-d",
      pg.database,
      "-c",
      sql,
    ];
  }
  const my = live.targets.mysql;
  // Without utf8mb4 the CLI sends latin1 and a non-ASCII table name never matches.
  return [
    "mysql",
    "--default-character-set=utf8mb4",
    `-u${my.user}`,
    `-p${my.password}`,
    my.database,
    "-e",
    sql,
  ];
}

export function main(page: Page): Locator {
  return page.getByRole("main");
}

export {
  expectShellPrints as terminalShows,
  terminal,
  typeInTerminal,
  waitConnected as waitForPrompt,
} from "./terminal-helpers";

function treeItem(page: Page, name: string): Locator {
  return main(page).getByRole("treeitem", { name, exact: true }).first();
}

// Expands each tree node in order (no-op when already expanded).
export async function expandTree(page: Page, path: string[]): Promise<void> {
  for (const name of path) {
    const item = treeItem(page, name);
    await expect(item).toBeVisible({ timeout: 20_000 });
    if ((await item.getAttribute("aria-expanded")) !== "true") {
      await item
        .locator('[data-pc-section="nodetogglebutton"]')
        .first()
        .click();
      await expect(item).toHaveAttribute("aria-expanded", "true", {
        timeout: 20_000,
      });
    }
  }
}

// A privileged save asks for a typed phrase on top of whatever dialog is open.
export async function confirmTypedName(page: Page): Promise<void> {
  const dialog = page
    .getByRole("dialog")
    .filter({ has: page.locator("label strong") })
    .last();
  const phrase = dialog.locator("label strong");
  await expect(phrase).toBeVisible({ timeout: 20_000 });
  await dialog
    .getByRole("textbox")
    .last()
    .fill(await phrase.innerText());
  await page.keyboard.press("Enter");
  await expect(dialog).toBeHidden({ timeout: 20_000 });
}

export async function openTreeItem(page: Page, name: string): Promise<void> {
  const item = treeItem(page, name);
  await expect(item).toBeVisible({ timeout: 20_000 });
  await item.getByText(name, { exact: true }).first().click();
}

export function grid(page: Page): Locator {
  return main(page).getByRole("grid").last();
}

export async function expectRow(
  page: Page,
  text: string | RegExp,
): Promise<void> {
  await expect(
    grid(page).getByRole("row").filter({ hasText: text }).first(),
  ).toBeVisible({ timeout: 20_000 });
}

// Opens a table whose identifiers need quoting and checks the Data and
// Columns tabs load its rows and column names.
export async function expectQuotedTable(
  page: Page,
  table: string,
  row: string,
  column: string,
  shotPrefix: string,
): Promise<void> {
  await openTreeItem(page, table);
  await expectRow(page, row);
  await liveShot(page, `${shotPrefix}-quoted-table-data`);
  await main(page).getByRole("tab", { name: "Columns" }).click();
  await expectRow(page, column);
  await liveShot(page, `${shotPrefix}-quoted-table-columns`);
}

// The seeded file tree shared by every file-server target.
export async function expectSeededFiles(page: Page): Promise<void> {
  const files = main(page);
  await expect(files.getByText("README.txt", { exact: true })).toBeVisible({
    timeout: 20_000,
  });
  await expect(files.getByText("text-5mb.txt", { exact: true })).toBeVisible();
  await expect(files.getByText("ünïcødé 目录", { exact: true })).toBeVisible();
  await files.getByText("many", { exact: true }).dblclick();
  await expect(files.getByText("file-00001.txt", { exact: true })).toBeVisible({
    timeout: 30_000,
  });
}

// Waits until the remote framebuffer canvas paints more than a flat colour.
export async function expectPaintedCanvas(page: Page): Promise<void> {
  const canvas = main(page).locator("canvas").first();
  await expect(canvas).toBeVisible({ timeout: 30_000 });
  await expect
    .poll(
      () =>
        canvas.evaluate((el: HTMLCanvasElement) => {
          const ctx = el.getContext("2d");
          if (!ctx || !el.width || !el.height) return 0;
          const { data } = ctx.getImageData(0, 0, el.width, el.height);
          const colours = new Set<number>();
          for (let i = 0; i < data.length && colours.size < 64; i += 4 * 97) {
            colours.add((data[i] << 16) | (data[i + 1] << 8) | data[i + 2]);
          }
          return colours.size;
        }),
      { timeout: 30_000, message: "remote desktop canvas stays blank" },
    )
    .toBeGreaterThan(2);
}
