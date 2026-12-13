import type { Page } from "@playwright/test";
import { expect, main, test } from "../smoke";
import { selectConnection } from "../fixtures";
import { enrollAgent, removeAgent } from "../agent";
import { docker, targetContainer } from "../docker";
import { snap, snapOverlay } from "../snap";

const engine = targetContainer("docker");
const hostRoots = ["/srv/stacks", "/opt/compose"];

interface Me {
  user: { id: string };
  csrfToken?: string;
}

async function me(page: Page): Promise<Me> {
  return (await (await page.request.get("/api/auth/me")).json()) as Me;
}

async function send(
  page: Page,
  method: "post" | "put" | "delete",
  url: string,
  data?: unknown,
) {
  const headers = { "X-CSRF-Token": (await me(page)).csrfToken ?? "" };
  return page.request[method](url, { headers, data });
}

async function login(page: Page, username: string, password: string) {
  await page.goto("/");
  await page.locator("#login-username").fill(username);
  await page.locator("input[type=password]").first().fill(password);
  await page.keyboard.press("Enter");
  const remindLater = page.getByRole("button", { name: "Remind me later" });
  const addConnection = page.getByRole("button", { name: "Add connection" });
  await remindLater.or(addConnection).first().waitFor();
  if (await remindLater.isVisible()) await remindLater.click();
  await addConnection.waitFor();
}

test("docker compose roots: an administrator sets them on an operator's shared connection, the operator sees them read-only", async ({
  page,
  browser,
  issues,
}) => {
  test.setTimeout(180_000);
  issues.allow(/status of 403/);
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto("/");
  const admin = await me(page);
  const username = `zzop${Date.now()}`;
  const password = "operator-pw-123456";
  const created = await send(page, "post", "/api/admin/users", {
    username,
    password,
    role: "operator",
    email: `${username}@example.com`,
  });
  expect(created.status(), await created.text()).toBe(201);
  const opID = ((await created.json()) as { id: string }).id;

  const ctx = await browser.newContext({
    baseURL: test.info().project.use.baseURL,
    storageState: { cookies: [], origins: [] },
    viewport: { width: 1440, height: 900 },
  });
  const op = await ctx.newPage();
  let connID = "";
  const agents: string[] = [];
  try {
    await login(op, username, password);
    const name = `zz-op-docker-${Date.now()}`;
    const conn = await send(op, "post", "/api/connections", {
      name,
      protocol: "docker",
      transport: "agent",
      config: {},
    });
    expect(conn.status(), await conn.text()).toBe(201);
    connID = ((await conn.json()) as { id: string }).id;
    docker("exec", engine, "mkdir", "-p", ...hostRoots);
    await selectConnection(op, name);
    await enrollAgent(op, "docker", "docker", (c) => agents.push(c));

    const loaded = (await (
      await op.request.get(`/api/connections/${connID}`)
    ).json()) as { version: number };
    const ownSet = await send(op, "put", `/api/connections/${connID}`, {
      version: loaded.version,
      name,
      transport: "agent",
      config: { compose_roots: "/srv/stacks" },
    });
    expect(ownSet.status(), "the operator cannot set roots").toBe(403);

    const shared = await send(op, "post", `/api/connections/${connID}/grants`, {
      subjectId: admin.user.id,
      access: "view",
    });
    expect(shared.status(), await shared.text()).toBe(201);

    const widen = await send(page, "put", `/api/connections/${connID}`, {
      version: loaded.version,
      name,
      config: { compose_roots: "/srv/stacks" },
      aiMode: "read_write",
    });
    expect(widen.status(), "the admin cannot change anything else").toBe(403);

    await selectConnection(page, name);
    await main(page)
      .getByRole("button", { name: "Admin settings", exact: true })
      .click();
    const dialog = page.getByRole("dialog", {
      name: `Admin settings: ${name}`,
    });
    await expect(dialog).toContainText(username);
    await expect(dialog).toContainText("Each change is audited");
    const roots = dialog.getByRole("textbox", {
      name: "Compose project roots",
    });
    await roots.fill("/srv/stacks\n/opt/compose");
    await expect(
      dialog.getByRole("textbox", { name: "Root pins" }),
    ).toHaveAttribute("readonly", "");
    await dialog.getByRole("button", { name: "Pin roots" }).click();
    const review = page.getByRole("dialog", { name: "Review root pins" });
    await expect(review).toContainText("/opt/compose", { timeout: 60_000 });
    await review.getByRole("button", { name: "Use these pins" }).click();
    await expect(
      dialog.getByRole("textbox", { name: "Root pins" }),
    ).toHaveValue(/^\/srv\/stacks \d+:\d+ \/.*\n\/opt\/compose \d+:\d+ \//);
    await snapOverlay(page, "admin-settings");
    await dialog.getByRole("button", { name: "Save admin settings" }).click();
    await expect(page.getByText("Admin settings saved").first()).toBeVisible();
    await expect(dialog).toBeHidden();

    const detail = (await (
      await op.request.get(`/api/connections/${connID}`)
    ).json()) as { config: Record<string, unknown> };
    expect(detail.config.compose_roots).toBe("/srv/stacks\n/opt/compose");
    const audit = await page.request.get(
      `/api/admin/users/${admin.user.id}/audit`,
    );
    const auditText = await audit.text();
    expect(auditText).toContain("admin_only_changes");
    expect(auditText).toContain(opID);
    expect(auditText).toContain("compose_root_pins");

    await selectConnection(op, name);
    await main(op)
      .getByRole("button", { name: "Edit connection", exact: true })
      .click();
    const form = op.getByRole("dialog", { name: "Edit connection" });
    const ownRoots = form.getByRole("textbox", {
      name: "Compose project roots",
    });
    await expect(ownRoots).toHaveValue("/srv/stacks\n/opt/compose");
    await expect(ownRoots).toHaveAttribute("readonly", "");
    await expect(
      form.getByText("Only an administrator can change this setting."),
      "the note covers the roots and their pins",
    ).toHaveCount(2);
    await snapOverlay(op, "owner-sees-roots-read-only");
    await form.getByRole("button", { name: "Save changes" }).click();
    await expect(op.getByText("Connection updated").first()).toBeVisible();
    await snap(op, "owner-saved-with-roots-kept");
  } finally {
    // The admin's workspace polls the shared connection; leave it before the
    // owner deletes it.
    await page.goto("about:blank");
    for (const agent of agents) removeAgent(agent);
    docker("exec", engine, "rm", "-rf", ...hostRoots);
    if (connID) await send(op, "delete", `/api/connections/${connID}`);
    await send(page, "post", `/api/admin/users/${opID}/deactivate`);
    await ctx.close();
  }
});
