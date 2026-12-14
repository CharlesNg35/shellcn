import type { Page } from "@playwright/test";
import { docker, targetContainer } from "../docker";
import { live } from "../env";
import { openSqlTab, sqlRunButton } from "../lifecycle-helpers";
import { expandTree, expect, main, test } from "../smoke";
import { snapCurrent } from "../snap";

// The real value of a masked column, read past the gateway.
function token(): string {
  const pg = live.targets.postgres;
  return docker(
    "exec",
    targetContainer("postgres"),
    "psql",
    "-tA",
    "-U",
    pg.user,
    "-d",
    pg.database,
    "-c",
    "select api_token from customers where api_token is not null order by 1 limit 1",
  ).trim();
}

async function runQuery(page: Page, sql: string): Promise<void> {
  const editor = main(page).getByRole("textbox", { name: "SQL editor" });
  await editor.click({ position: { x: 8, y: 8 } });
  await page.keyboard.press("ControlOrMeta+a");
  await page.keyboard.press("Backspace");
  await page.keyboard.insertText(sql);
  await page.keyboard.press("Escape");
  await sqlRunButton(page).click();
  const confirm = page.getByRole("dialog", { name: "Confirm execution" });
  if (await confirm.isVisible({ timeout: 1500 }).catch(() => false))
    await confirm.getByRole("button", { name: "Run query" }).click();
  await expect(main(page).getByText("3 rows")).toBeVisible({ timeout: 20_000 });
}

test("query console masks a secret column by its source, also under an alias or in a whole row", async ({
  page,
  connectLive,
}) => {
  const secret = token();
  expect(secret.length).toBeGreaterThan(0);
  const frames: string[] = [];
  page.on("websocket", (ws) =>
    ws.on("framereceived", (f) => frames.push(String(f.payload))),
  );
  await connectLive("postgresql");
  await expandTree(page, ["Databases"]);
  await openSqlTab(page, "shop");

  await runQuery(
    page,
    "select id, api_token as t1 from customers where api_token is not null order by id limit 3",
  );
  await expect(main(page).getByText("********", { exact: true })).toHaveCount(
    3,
  );
  await snapCurrent(page, "alias-masked");
  await runQuery(
    page,
    "select c from customers c where api_token is not null order by id limit 3",
  );
  await expect(main(page).getByText("********", { exact: true })).toHaveCount(
    3,
  );
  await snapCurrent(page, "whole-row-masked");
  expect(frames.some((f) => f.includes(secret))).toBe(false);
});
