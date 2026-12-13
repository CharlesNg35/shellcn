import type { Browser, BrowserContext, Page } from "@playwright/test";
import { connectionId, csrfToken } from "../k8s/proxy";
import { live } from "../env";
import { probedConfigValue } from "../manifest";
import { liveShot } from "../screens";
import { openConnection, uniqueName } from "../fixtures";
import {
  expect,
  main,
  terminalShows,
  test,
  typeInTerminal,
  waitForPrompt,
} from "../smoke";

const ENDED = "Your access to this connection has ended.";

async function createOperator(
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

async function grant(admin: Page, connId: string, userId: string) {
  const res = await admin.request.post(`/api/connections/${connId}/grants`, {
    headers: { "X-CSRF-Token": await csrfToken(admin) },
    data: { subjectId: userId, access: "privileged" },
  });
  expect(res.status(), await res.text()).toBe(201);
  return ((await res.json()) as { id: string }).id;
}

// A fresh browser signed in as the user, with nothing of the admin's state.
async function signIn(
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

// Opens the shell stream by hand, the way a script holding the cookie would,
// and records how the server ends it.
async function openRawShell(page: Page, connId: string): Promise<void> {
  const token = await csrfToken(page);
  await page.evaluate(
    async ({ connId, token }) => {
      const res = await fetch(`/api/connections/${connId}/tickets`, {
        method: "POST",
        headers: { "Content-Type": "application/json", "X-CSRF-Token": token },
        body: JSON.stringify({ routeId: "ssh.shell", params: {} }),
      });
      const { ticket } = (await res.json()) as { ticket: string };
      const url = `${location.protocol === "https:" ? "wss" : "ws"}://${location.host}/api/connections/${connId}/x/ssh.shell?ticket=${encodeURIComponent(ticket)}`;
      const w = window as unknown as { rawShell: Record<string, unknown> };
      w.rawShell = { state: "connecting" };
      const ws = new WebSocket(url);
      ws.onopen = () => (w.rawShell.state = "open");
      ws.onclose = (ev) => {
        w.rawShell.state = "closed";
        w.rawShell.code = ev.code;
        w.rawShell.reason = ev.reason;
      };
    },
    { connId, token },
  );
  await expect.poll(async () => (await rawShell(page)).state).toBe("open");
}

function rawShell(page: Page): Promise<Record<string, unknown>> {
  return page.evaluate(
    () => (window as unknown as { rawShell: Record<string, unknown> }).rawShell,
  );
}

// Records, from now on, whether the page ever offers to reconnect: the notice
// of a stream ended for good may show only briefly before the page moves on.
async function watchForReconnect(page: Page): Promise<void> {
  await page.evaluate(() => {
    const w = window as unknown as { offeredReconnect: boolean };
    w.offeredReconnect = false;
    const check = () => {
      for (const b of document.querySelectorAll("button")) {
        if (/^\s*Reconnect/.test(b.textContent ?? ""))
          w.offeredReconnect = true;
      }
    };
    new MutationObserver(check).observe(document.body, {
      subtree: true,
      childList: true,
      characterData: true,
    });
  });
}

function offeredReconnect(page: Page): Promise<boolean> {
  return page.evaluate(
    () => (window as unknown as { offeredReconnect: boolean }).offeredReconnect,
  );
}

test("a password change ends the shells a stolen cookie holds and keeps the new session", async ({
  page,
  browser,
  connectLive,
}) => {
  test.setTimeout(240_000);
  const conn = await connectLive("ssh");
  const connId = await connectionId(page, conn.name);
  const oldPassword = "old-pass-123456";
  const user = await createOperator(page, oldPassword);
  await grant(page, connId, user.id);

  const mine = await signIn(browser, user.username, oldPassword);
  // The attacker copied the cookie: same session, another browser.
  const stolen = await browser.newContext({
    storageState: await mine.context.storageState(),
    viewport: { width: 1440, height: 900 },
  });
  const thief = await stolen.newPage();
  await thief.goto("/");
  await openConnection(thief, conn.name);
  await waitForPrompt(thief);
  await typeInTerminal(thief, "echo stolen-$((6*7))");
  await terminalShows(thief, "stolen-42");
  await openRawShell(thief, connId);
  await watchForReconnect(thief);

  const changed = await mine.page.request.post("/api/auth/me/password", {
    headers: { "X-CSRF-Token": await csrfToken(mine.page) },
    data: { currentPassword: oldPassword, newPassword: "new-pass-654321" },
  });
  expect(changed.status(), await changed.text()).toBeLessThan(300);

  await expect
    .poll(async () => (await rawShell(thief)).code, { timeout: 10_000 })
    .toBe(4403);
  expect((await rawShell(thief)).reason).toBe(ENDED);
  console.log("RAW", JSON.stringify(await rawShell(thief)));
  // The stolen session is signed out, not offered its shell back.
  await expect(thief.locator("#login-username")).toBeVisible({
    timeout: 15_000,
  });
  expect(await offeredReconnect(thief)).toBe(false);
  await liveShot(thief, "access-loss-stolen-session");

  // The browser that changed the password keeps working.
  expect((await mine.page.request.get("/api/auth/me")).status()).toBe(200);
  await mine.page.reload();
  await openConnection(mine.page, conn.name);
  await waitForPrompt(mine.page);
  await typeInTerminal(mine.page, "echo mine-$((6*7))");
  await terminalShows(mine.page, "mine-42");
  await liveShot(mine.page, "access-loss-own-session");

  await stolen.close();
  await mine.context.close();
});

test("a revoked grantee's shell ends for good and the connection shows disconnected", async ({
  page,
  browser,
  connectLive,
}) => {
  test.setTimeout(240_000);
  const conn = await connectLive("ssh");
  const connId = await connectionId(page, conn.name);
  const password = "grantee-pass-123456";
  const user = await createOperator(page, password);
  const grantId = await grant(page, connId, user.id);

  const grantee = await signIn(browser, user.username, password);
  await openConnection(grantee.page, conn.name);
  await waitForPrompt(grantee.page);
  await typeInTerminal(grantee.page, "echo granted-$((6*7))");
  await terminalShows(grantee.page, "granted-42");
  await watchForReconnect(grantee.page);

  const revoked = await page.request.delete(
    `/api/connections/${connId}/grants/${grantId}`,
    { headers: { "X-CSRF-Token": await csrfToken(page) } },
  );
  expect(revoked.status(), await revoked.text()).toBeLessThan(300);

  // The connection leaves the workspace with a reason, and nothing offers to
  // reconnect a shell the grantee may no longer open.
  await expect(
    grantee.page.getByText("Connection unavailable").first(),
  ).toBeVisible({ timeout: 15_000 });
  await expect(
    main(grantee.page).getByRole("button", { name: "Disconnect" }),
  ).toHaveCount(0);
  await expect(
    grantee.page.getByRole("treeitem", { name: new RegExp(conn.name) }),
  ).toHaveCount(0);
  expect(await offeredReconnect(grantee.page)).toBe(false);
  await liveShot(grantee.page, "access-loss-revoked");
  await grantee.context.close();
});

test("unsharing a credential ends the shell that signed in with it", async ({
  page,
  browser,
}) => {
  test.setTimeout(240_000);
  const t = live.targets.ssh;
  const csrf = { "X-CSRF-Token": await csrfToken(page) };
  const cred = await page.request.post("/api/credentials", {
    headers: csrf,
    data: {
      name: uniqueName("al-cred"),
      kind: "ssh_password",
      values: { username: t.user, password: t.password },
    },
  });
  expect(cred.status(), await cred.text()).toBe(201);
  const credId = ((await cred.json()) as { id: string }).id;
  const password = "holder-pass-123456";
  const user = await createOperator(page, password);
  const shared = await page.request.post(`/api/credentials/${credId}/grants`, {
    headers: csrf,
    data: { subjectId: user.id, access: "view" },
  });
  expect(shared.status(), await shared.text()).toBe(201);
  const shareId = ((await shared.json()) as { id: string }).id;

  // The holder builds a connection that signs in with the shared credential.
  const holder = await signIn(browser, user.username, password);
  const config = {
    host: t.host,
    port: t.port,
    user: t.user,
    auth: "stored_password",
    credential_password_id: credId,
  };
  const name = uniqueName("al-borrowed");
  const created = await holder.page.request.post("/api/connections", {
    headers: { "X-CSRF-Token": await csrfToken(holder.page) },
    data: {
      name,
      protocol: "ssh",
      transport: "direct",
      config: {
        ...config,
        host_key: await probedConfigValue(
          holder.page.request,
          await csrfToken(holder.page),
          "ssh",
          "host_key",
          config,
        ),
      },
    },
  });
  expect(created.status(), await created.text()).toBe(201);
  await holder.page.reload();
  await openConnection(holder.page, name);
  await waitForPrompt(holder.page);
  await typeInTerminal(holder.page, "echo borrowed-$((6*7))");
  await terminalShows(holder.page, "borrowed-42");
  await watchForReconnect(holder.page);

  const revoked = await page.request.delete(
    `/api/credentials/${credId}/grants/${shareId}`,
    { headers: csrf },
  );
  expect(revoked.status(), await revoked.text()).toBeLessThan(300);

  // The connection stays the holder's, but its session is gone: it shows as
  // disconnected and nothing offers to reconnect a shell that cannot sign in.
  await expect(
    main(holder.page).getByRole("button", { name: "Connect", exact: true }),
  ).toBeVisible({ timeout: 15_000 });
  expect(await offeredReconnect(holder.page)).toBe(false);
  await liveShot(holder.page, "access-loss-credential-unshared");
  await holder.context.close();
});
