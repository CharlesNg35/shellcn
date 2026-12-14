import { readFile } from "node:fs/promises";
import type { Page } from "@playwright/test";
import { createOperator, signIn } from "../users";
import { liveShot } from "../screens";
import { expect, main, test } from "../smoke";

async function exportAs(page: Page, label: string) {
  await main(page).getByTestId("audit-export").click();
  const menu = page.getByTestId("audit-export-menu");
  await expect(menu).toBeVisible();
  const [download] = await Promise.all([
    page.waitForEvent("download"),
    menu.getByRole("menuitem", { name: label }).click(),
  ]);
  return {
    name: download.suggestedFilename(),
    text: await readFile((await download.path())!, "utf8"),
  };
}

test("a user exports their own activity, every matching row, without internal errors", async ({
  page,
  browser,
}) => {
  const password = "audit-export-123456";
  const user = await createOperator(page, password);
  const own = await signIn(browser, user.username, password);
  await own.page.goto("/settings/activity");
  await expect(main(own.page).locator("tbody tr").first()).toBeVisible();

  const menu = own.page.getByTestId("audit-export-menu");
  await liveShot(own.page, "audit-export-menu", async () => {
    if (!(await menu.isVisible()))
      await main(own.page).getByTestId("audit-export").click();
    await expect(menu).toBeVisible();
  });
  await own.page.keyboard.press("Escape");

  const csv = await exportAs(own.page, "Export as CSV");
  expect(csv.name).toMatch(new RegExp(`^audit-${user.username}-.*\\.csv$`));
  const lines = csv.text
    .replace(/^\uFEFF/, "")
    .trim()
    .split(/\r?\n/);
  expect(lines[0]).toBe(
    "time,event,risk,result,connectionId,remoteAddr,params",
  );
  expect(csv.text).toContain("auth.login");
  // One export, one toast and one notification.
  await expect(own.page.getByText("Audit exported")).toHaveCount(1);
  await own.page.waitForTimeout(1000);
  await expect(own.page.getByText("Audit exported")).toHaveCount(1);
  await expect(
    own.page.getByRole("button", { name: "Notifications, 1 unread" }),
  ).toBeVisible();
  // The toast fades, so each theme's capture starts from a fresh export
  // once the previous toast is gone.
  await liveShot(own.page, "audit-export-done", async () => {
    await expect(own.page.getByText("Audit exported")).toHaveCount(0, {
      timeout: 10_000,
    });
    await exportAs(own.page, "Export as JSON");
    await expect(own.page.getByText("Audit exported")).toHaveCount(1);
    // Past the toast's enter transition.
    await own.page.waitForTimeout(500);
  });
  await own.context.close();

  // The admin's export of that user carries the error column and the
  // export itself is in the admin's audit.
  const me = (await (await page.request.get("/api/auth/me")).json()) as {
    user: { id: string };
  };
  await page.goto(`/settings/users/${user.id}`);
  await main(page).getByRole("tab", { name: /Audit/ }).click();
  await expect(
    page.getByRole("tabpanel").locator("tbody tr").first(),
  ).toBeVisible();
  const nd = await exportAs(page, "Export as NDJSON");
  const rows = nd.text
    .trim()
    .split("\n")
    .map((l) => JSON.parse(l) as Record<string, unknown>);
  expect(rows.length).toBeGreaterThan(0);
  expect(Object.keys(rows[0])).toContain("error");
  expect(rows.some((r) => r.event === "auth.login")).toBe(true);
  const audit = (await (
    await page.request.get(
      `/api/admin/users/${me.user.id}/audit?event=audit.export`,
    )
  ).json()) as { items: { params?: Record<string, string> }[] };
  expect(
    audit.items.some(
      (i) =>
        i.params?.subject === user.id &&
        i.params?.format === "ndjson" &&
        i.params?.outcome === "complete",
    ),
  ).toBe(true);
});
