import type { Page } from "@playwright/test";
import { a11yViolations } from "../a11y";
import { expect, test } from "../smoke";

async function expectClean(page: Page, name: string): Promise<void> {
  for (const dark of [false, true]) {
    await page.evaluate(
      (d) => document.documentElement.classList.toggle("dark", d),
      dark,
    );
    await page.mouse.move(0, 0);
    await page.waitForTimeout(400);
    const violations = await a11yViolations(page);
    expect(
      violations,
      `${name} (${dark ? "dark" : "light"}) has serious/critical axe issues`,
    ).toEqual([]);
  }
}

const PAGES: { name: string; path: string; ready: RegExp }[] = [
  { name: "home", path: "/", ready: /Add connection/ },
  { name: "settings", path: "/settings", ready: /Settings/ },
  { name: "users", path: "/settings/users", ready: /Users/ },
  { name: "protocols", path: "/settings/protocols", ready: /Protocols/ },
  { name: "profile", path: "/settings/profile", ready: /Profile/ },
];

test.describe("shell pages have no serious or critical axe issues", () => {
  for (const p of PAGES) {
    test(p.name, async ({ page }) => {
      await page.goto(p.path);
      await expect(page.getByText(p.ready).first()).toBeVisible({
        timeout: 20_000,
      });
      await page.waitForLoadState("networkidle").catch(() => {});
      await expectClean(page, p.name);
    });
  }

  test("user detail", async ({ page }) => {
    await page.goto("/settings/users");
    await page.getByRole("row").filter({ hasText: "admin" }).first().click();
    await expect(page).toHaveURL(/\/settings\/users\/.+/);
    await page.waitForLoadState("networkidle").catch(() => {});
    await expectClean(page, "user detail");
  });
});

test.describe("signed out", () => {
  test.use({ storageState: { cookies: [], origins: [] } });

  test("login", async ({ page }) => {
    await page.goto("/login");
    await expect(page.locator("#login-username")).toBeVisible();
    await expectClean(page, "login");
  });
});
