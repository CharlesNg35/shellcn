import type { Page } from "@playwright/test";
import { selectConnection } from "../fixtures";
import { setTheme, snap, snapCurrent } from "../snap";
import { expect, grid, main, openTreeItem, test } from "../smoke";

async function preferences(page: Page, prefs: Record<string, unknown>) {
  await page.evaluate(
    (p) => localStorage.setItem("shellcn.preferences", JSON.stringify(p)),
    prefs,
  );
  await page.reload();
}

const cellPadding = (page: Page, selector: string) =>
  page
    .locator(selector)
    .first()
    .evaluate((td) => getComputedStyle(td).paddingTop);

test("table controls: postgresql sessions filter and pause", async ({
  page,
  connectLive,
}) => {
  await connectLive("postgresql");
  await openTreeItem(page, "Server activity");
  await main(page).getByRole("tab", { name: "Sessions" }).click();
  const activeOnly = main(page).getByRole("switch", { name: "Active only" });
  await expect(activeOnly).toBeChecked();
  await expect(grid(page).locator("tbody tr").first()).toBeVisible();
  const states = () =>
    grid(page).locator('td[data-col="state"]').allInnerTexts();
  expect((await states()).every((s) => s.trim() === "active")).toBe(true);
  await snap(page, "pg-sessions-active-only");

  await activeOnly.click();
  await expect(activeOnly).not.toBeChecked();
  await expect
    .poll(async () => (await states()).some((s) => s.trim() !== "active"))
    .toBe(true);

  const pause = main(page).locator('[data-test="table-auto-refresh-pause"]');
  await expect(pause).toHaveAttribute("aria-pressed", "false");
  await pause.click();
  await expect(pause).toHaveAttribute("aria-pressed", "true");
  await expect(pause).toContainText("Paused");
  await main(page).locator('[data-test="table-auto-refresh-interval"]').click();
  await page.getByRole("menuitem", { name: /Every 10 s/ }).click();
  await expect(pause).toHaveAttribute("aria-pressed", "false");
  await expect(pause).toContainText("10 s");
  await snap(page, "pg-sessions-all-every-10s");

  // The choice survives reopening the table.
  await page.reload();
  await main(page)
    .getByRole("button", { name: "Connect", exact: true })
    .click();
  await expect(
    main(page).getByRole("button", { name: "Disconnect" }),
  ).toBeVisible({ timeout: 30_000 });
  await openTreeItem(page, "Server activity");
  await main(page).getByRole("tab", { name: "Sessions" }).click();
  await expect(
    main(page).getByRole("switch", { name: "Active only" }),
  ).not.toBeChecked();

  // A session's state badge in its detail is coloured like the table's.
  await grid(page).locator("tbody tr").first().click();
  const badge = main(page)
    .locator('[data-pc-name="tag"]', { hasText: /^(active|idle)$/ })
    .first();
  await expect(badge).toBeVisible();
  await expect(badge).toHaveClass(/emerald|surface/);
  await snap(page, "pg-session-detail-badge");
});

test("table controls: mysql processlist hides sleeping threads", async ({
  page,
  connectLive,
}) => {
  await connectLive("mysql");
  await openTreeItem(page, "Server activity");
  const hide = main(page).getByRole("switch", { name: "Hide sleeping" });
  await expect(hide).toBeChecked();
  await expect(grid(page).getByRole("row", { name: /Daemon/ })).toHaveCount(0);
  await snap(page, "mysql-processlist-hide-sleeping");
  await hide.click();
  await expect(
    grid(page)
      .getByRole("row")
      .filter({ hasText: /Sleep|Daemon/ })
      .first(),
  ).toBeVisible();
  await snap(page, "mysql-processlist-all");
});

test("preferences: compact density reaches the app's own tables", async ({
  page,
  connectLive,
}) => {
  await connectLive("postgresql");
  await preferences(page, { density: "compact", defaultPageSize: 25 });
  await expect(page.locator("html")).toHaveAttribute("data-density", "compact");
  await page.goto("/settings/users");
  await expect(page.locator("tbody tr").first()).toBeVisible();
  expect(await cellPadding(page, "tbody td")).toBe("2px");
  await snap(page, "users-compact");

  await preferences(page, { density: "comfortable", defaultPageSize: 25 });
  await expect(page.locator("tbody tr").first()).toBeVisible();
  expect(await cellPadding(page, "tbody td")).toBe("8px");
  await snap(page, "users-comfortable");
});

test("connection picker: reaches a connection from the rail and the drawer", async ({
  page,
  connectLive,
}) => {
  const conn = await connectLive("postgresql");
  for (const width of [1024, 700]) {
    await page.setViewportSize({ width, height: 900 });
    await selectConnection(page, conn.name);
    await expect(page).toHaveURL(/\/c\//);
  }
});

test("grid header: keyboard focus ring stays inside a short viewport", async ({
  page,
  connectLive,
}) => {
  await connectLive("postgresql");
  await openTreeItem(page, "Server activity");
  await main(page).getByRole("tab", { name: "Sessions" }).click();
  await page.setViewportSize({ width: 720, height: 450 });
  const head = grid(page).locator("th[tabindex='0']").first();
  await expect(head).toBeVisible();
  for (const theme of ["light", "dark"] as const) {
    await setTheme(page, theme);
    // Arrive by keyboard so the browser shows its focus-visible ring.
    await head.focus();
    await page.keyboard.press("Tab");
    await page.keyboard.press("Shift+Tab");
    await expect(head).toBeFocused();
    const ring = await head.evaluate((th) => {
      const s = getComputedStyle(th);
      return {
        visible: th.matches(":focus-visible"),
        offset: parseFloat(s.outlineOffset),
        width: parseFloat(s.outlineWidth),
      };
    });
    expect(ring.visible).toBe(true);
    expect(ring.width).toBeGreaterThan(0);
    expect(ring.offset + ring.width).toBeLessThanOrEqual(0);
    await snapCurrent(page, "header-focus-720x450");
  }
});
