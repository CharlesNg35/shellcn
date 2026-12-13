import type { Browser, BrowserContext, Page } from "@playwright/test";
import { expect } from "@playwright/test";
import { csrfToken } from "./k8s/proxy";
import { uniqueName } from "./fixtures";

export async function createOperator(
  admin: Page,
  password: string,
): Promise<{ id: string; username: string }> {
  const username = uniqueName("al-op").replace(/[^a-z0-9]/gi, "");
  const created = await admin.request.post("/api/admin/users", {
    headers: { "X-CSRF-Token": await csrfToken(admin) },
    data: {
      username,
      password,
      role: "operator",
      email: `${username}@example.com`,
    },
  });
  expect(created.status(), await created.text()).toBe(201);
  return { id: ((await created.json()) as { id: string }).id, username };
}

// A fresh browser signed in as the user, with nothing of the admin's state.
export async function signIn(
  browser: Browser,
  username: string,
  password: string,
): Promise<{ context: BrowserContext; page: Page }> {
  const context = await browser.newContext({
    storageState: { cookies: [], origins: [] },
    viewport: { width: 1440, height: 900 },
  });
  const page = await context.newPage();
  await page.goto("/");
  await page.locator("#login-username").fill(username);
  await page.locator("input[type=password]").first().fill(password);
  await page.keyboard.press("Enter");
  const remindLater = page.getByRole("button", { name: "Remind me later" });
  await remindLater
    .or(page.getByRole("searchbox").first())
    .first()
    .waitFor({ timeout: 30_000 });
  if (await remindLater.isVisible()) await remindLater.click();
  return { context, page };
}
