import type { Page } from "@playwright/test";
import { live } from "../env";
import { uniqueName } from "../fixtures";
import { expect, test } from "../smoke";

// One revalidation (20 s) plus the request itself; a change must not wait for
// a reload or a second poll.
const WITHIN_ONE_POLL = 25_000;

async function csrf(page: Page): Promise<Record<string, string>> {
  const me = await page.request.get("/api/auth/me");
  const { csrfToken } = (await me.json()) as { csrfToken: string };
  return { "X-CSRF-Token": csrfToken };
}

function row(page: Page, id: string) {
  return page.locator(`[data-connection-id="${id}"]`);
}

test("the sidebar follows connections created, renamed and deleted elsewhere within one poll", async ({
  page,
}) => {
  test.setTimeout(180_000);
  const ssh = live.targets.ssh;
  const config = {
    host: ssh.host,
    port: ssh.port,
    user: ssh.user,
    auth: "password",
    password: ssh.password,
  };
  await page.goto("/");
  await expect(
    page.getByRole("textbox", { name: "Search connections" }),
  ).toBeVisible();
  const headers = await csrf(page);

  const name = uniqueName("catalog-sync");
  const created = await page.request.post("/api/connections", {
    headers,
    data: { name, protocol: "ssh", transport: "direct", config },
  });
  expect(created.status()).toBe(201);
  const { id } = (await created.json()) as { id: string };
  await expect(row(page, id)).toContainText(name, {
    timeout: WITHIN_ONE_POLL,
  });

  const renamed = `${name}-renamed`;
  const updated = await page.request.put(`/api/connections/${id}`, {
    headers,
    data: {
      name: renamed,
      config,
      preserveCredentials: ["password"],
    },
  });
  expect(updated.status()).toBe(200);
  await expect(row(page, id)).toContainText(renamed, {
    timeout: WITHIN_ONE_POLL,
  });

  // Nothing changed: each revalidation is an empty 304. Full reads for agent
  // presence (when the catalog lists an agent) are not conditional.
  const revalidations: number[] = [];
  page.on("response", (res) => {
    const req = res.request();
    if (
      new URL(res.url()).pathname === "/api/connections" &&
      req.headers()["if-none-match"]
    )
      revalidations.push(res.status());
  });
  await page.waitForTimeout(21_000);
  expect(revalidations.length).toBeGreaterThan(0);
  expect(revalidations.every((status) => status === 304)).toBe(true);

  const removed = await page.request.delete(`/api/connections/${id}`, {
    headers,
  });
  expect(removed.status()).toBe(200);
  await expect(row(page, id)).toHaveCount(0, { timeout: WITHIN_ONE_POLL });
});

test("opening a connection deleted elsewhere says so and goes home", async ({
  page,
}) => {
  test.setTimeout(120_000);
  const ssh = live.targets.ssh;
  await page.goto("/");
  const headers = await csrf(page);
  const created = await page.request.post("/api/connections", {
    headers,
    data: {
      name: uniqueName("catalog-gone"),
      protocol: "ssh",
      transport: "direct",
      config: {
        host: ssh.host,
        port: ssh.port,
        user: ssh.user,
        auth: "password",
        password: ssh.password,
      },
    },
  });
  const { id } = (await created.json()) as { id: string };
  await page.goto(`/c/${id}`);
  await expect(row(page, id)).toBeVisible();

  await page.request.delete(`/api/connections/${id}`, { headers });
  await page
    .getByRole("main")
    .getByRole("button", { name: "Connect", exact: true })
    .click();

  await expect(
    page.getByText("This connection was deleted or you no longer have access."),
  ).toBeVisible({ timeout: 15_000 });
  await expect(page).not.toHaveURL(new RegExp(`/c/${id}`));
  await expect(row(page, id)).toHaveCount(0);
});
