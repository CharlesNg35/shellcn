import type { Page } from "@playwright/test";
import { expectNoA11yIssues as expectClean } from "../a11y";
import { expect, main, test } from "../smoke";

async function expectSidebarHasConnections(page: Page): Promise<void> {
  // The sidebar rows carry most of the shell's controls; an empty DB would
  // let their violations slip through.
  await expect(page.locator("[data-connection-id]").first()).toBeVisible({
    timeout: 20_000,
  });
}

const PAGES: {
  name: string;
  path: string;
  ready: (page: Page) => ReturnType<Page["getByRole"]>;
}[] = [
  {
    name: "home",
    path: "/",
    ready: (p) => p.getByRole("button", { name: "Add connection" }),
  },
  {
    name: "settings",
    path: "/settings",
    ready: (p) => p.getByRole("heading", { name: "Settings" }),
  },
  {
    name: "users",
    path: "/settings/users",
    ready: (p) => p.getByRole("row").filter({ hasText: "admin" }),
  },
  {
    name: "protocols",
    path: "/settings/protocols",
    ready: (p) => p.getByRole("heading", { name: "Protocols" }),
  },
  {
    name: "profile",
    path: "/settings/profile",
    ready: (p) => p.getByRole("heading", { name: "My Profile" }),
  },
];

test.describe("shell pages have no serious or critical axe issues", () => {
  test.describe.configure({ mode: "serial" });

  test("connection workspace", async ({ page, connectLive }) => {
    await connectLive("ssh");
    await expect(main(page).locator(".xterm").first()).toBeVisible({
      timeout: 30_000,
    });
    await expectClean(page, "connection workspace");
  });

  for (const p of PAGES) {
    test(p.name, async ({ page }) => {
      await page.goto(p.path);
      await expect(p.ready(page).first()).toBeVisible({ timeout: 20_000 });
      await expectSidebarHasConnections(page);
      await page.waitForLoadState("networkidle").catch(() => {});
      await expectClean(page, p.name);
    });
  }

  test("user detail", async ({ page }) => {
    await page.goto("/settings/users");
    await page.getByRole("row").filter({ hasText: "admin" }).first().click();
    await expect(page).toHaveURL(/\/settings\/users\/.+/);
    await expectSidebarHasConnections(page);
    await page.waitForLoadState("networkidle").catch(() => {});
    await expectClean(page, "user detail");
  });
});

test.describe("signed out", () => {
  test.use({ storageState: { cookies: [], origins: [] } });

  test("login", async ({ page, issues }) => {
    // Signed out, the session probe answers 401 by design.
    issues.allow(/status of 401/);
    await page.goto("/login");
    await expect(page.locator("#login-username")).toBeVisible();
    await expectClean(page, "login");
  });
});
