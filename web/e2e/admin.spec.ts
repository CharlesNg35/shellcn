import { randomUUID } from "node:crypto";
import { test, expect } from "@playwright/test";

// The mock API keeps state for the whole run, so every run needs fresh names.
const unique = (prefix: string) => `${prefix}-${randomUUID().slice(0, 8)}`;

test("admin creates a user from the Users view", async ({ page }) => {
  const username = unique("e2e-user");
  await page.goto("/settings");
  await page.getByRole("link", { name: "Users & access" }).click();
  await expect(page).toHaveURL(/\/settings\/users/);

  await page.getByRole("button", { name: "New user" }).click();
  await page.locator("#user-username").fill(username);
  await page.locator('input[type="password"]').fill("s3cret-pw");
  await page.getByRole("button", { name: "Create user" }).click();

  await expect(
    page.getByRole("cell", { name: username, exact: true }),
  ).toBeVisible();
});

test("admin invites a user and the invitee accepts via the link", async ({
  page,
}) => {
  const email = `${unique("invitee")}@example.com`;
  await page.goto("/settings/users");
  await page.getByRole("tab", { name: "Invitations" }).click();

  await page.getByRole("button", { name: "Invite user" }).click();
  await page.locator("#invite-email").fill(email);
  await page.getByRole("button", { name: "Create invitation" }).click();

  const link = await page.getByText(/\/invite\//).innerText();
  const token = link.split("/invite/")[1];
  expect(token).toBeTruthy();

  await page.goto(`/invite/${token}`);
  await expect(page.locator("body")).toContainText(email);
  await page.locator("#invite-username").fill(unique("invited-user"));
  await page.locator('input[type="password"]').fill("s3cret-pw");
  await page.getByRole("button", { name: "Create account" }).click();

  await expect(page).not.toHaveURL(/\/invite\//);
});
