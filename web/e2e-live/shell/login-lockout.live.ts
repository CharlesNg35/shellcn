import { test, expect } from "../fixtures";
import { csrfToken } from "../k8s/proxy";
import { liveShot } from "../screens";

test("an admin unlocks a locked sign-in from the Users page", async ({
  page,
  playwright,
  baseURL,
}) => {
  await page.goto("/");
  const name = `locked${Date.now()}`;
  const created = await page.request.post("/api/admin/users", {
    headers: { "X-CSRF-Token": await csrfToken(page) },
    data: {
      username: name,
      password: "right-pw-123",
      role: "viewer",
      email: `${name}@example.com`,
    },
  });
  expect(created.status(), await created.text()).toBe(201);

  const anon = await playwright.request.newContext({ baseURL });
  // Each attempt claims a new client address through the loopback proxy, so
  // only the per-account lockout can refuse it.
  let client = 0;
  const login = (password: string, spelling = name) =>
    anon
      .post("/api/auth/login", {
        data: { username: spelling, password },
        headers: { "X-Forwarded-For": `198.51.100.${++client}` },
      })
      .then((r) => r.status());
  const statuses: number[] = [];
  for (let i = 0; i < 10; i++) statuses.push(await login("wrong"));
  expect(statuses).toEqual(Array(10).fill(401));
  expect(await login("right-pw-123")).toBe(429);

  await page.goto("/settings/users");
  const row = page.getByRole("row", { name: new RegExp(name) });
  await expect(row).toContainText("Sign-in locked");
  const unlock = row.getByRole("button", {
    name: `Unlock sign-in for ${name}`,
  });
  await expect(unlock).toBeVisible();
  await liveShot(page, "login-lockout-row");

  await unlock.click();
  const dialog = page.getByRole("alertdialog").or(page.getByRole("dialog"));
  await expect(dialog).toContainText("Unlock sign-in");
  await liveShot(page, "login-lockout-confirm");
  await dialog.getByRole("button", { name: "Unlock" }).click();
  await expect(page.getByText("Sign-in unlocked")).toBeVisible();
  await expect(dialog).toBeHidden();
  await expect(row).not.toContainText("Sign-in locked");
  await liveShot(page, "login-lockout-done");

  expect(await login("right-pw-123")).toBe(200);
  await anon.dispose();
});
