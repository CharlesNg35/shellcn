import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { expect, test } from "../smoke";
import {
  connectionId,
  csrfToken,
  deployNginx,
  embedLikePanel,
  mintProxyOpening,
  redeemProxyOpening,
  removeNginx,
} from "./proxy";

const probe = readFileSync(
  fileURLToPath(new URL("./webproxy-probe.html", import.meta.url)),
  "utf8",
);
const name = "shellcn-live-proxy-probe";

const conf = String.raw`server {
  listen 80;
  absolute_redirect off;
  root /usr/share/nginx/html;
  location = /r/scheme-only { return 302 "http:/api/auth/me"; }
  location = /r/script { return 302 "javascript:alert(1)"; }
  location = /r/tab { return 302 "/\tapi/auth/me"; }
  location = /r/escape { return 302 "/../../../../../../api/auth/me"; }
  location = /evil-sw.js {
    default_type application/javascript;
    return 200 "self.addEventListener('fetch', e => e.respondWith(new Response('<h1>owned</h1>', { headers: { 'content-type': 'text/html' } })));";
  }
}`;

test.afterAll(() => removeNginx(name));

test("a hostile proxied workload cannot act as the user on the app", async ({
  page,
  connectLive,
  issues,
}) => {
  test.setTimeout(300_000);
  // The probe's own failed attacks are logged by the browser.
  issues.allow(/blocked by CORS policy/);
  issues.allow(/in a sandboxed frame whose 'allow-popups'/);
  issues.allow(/Failed to load resource: net::ERR_FAILED/);
  issues.allow(/status of 404 \(Not Found\)/);
  issues.allow(/status of 502 \(Bad Gateway\)/);
  issues.allow(/status of 403 \(Forbidden\)/);
  deployNginx(name, { "index.html": probe }, conf);
  const conn = await connectLive("kubernetes");
  const id = await connectionId(page, conn.name);
  const appOrigin = new URL(page.url()).origin;
  const path = `/pods/live/${name}/80/`;
  const meBefore = (await (await page.request.get("/api/auth/me")).json()) as {
    user: { username: string };
  };
  const attacker = `proxyatk${Date.now()}`;
  const created = await page.request.post("/api/admin/users", {
    headers: { "X-CSRF-Token": await csrfToken(page) },
    data: {
      username: attacker,
      password: "attacker-pw-123",
      role: "viewer",
      email: `${attacker}@example.com`,
    },
  });
  expect(created.status(), await created.text()).toBe(201);

  // The app origin never serves proxied content.
  expect(
    (await page.request.get(`/api/connections/${id}/proxy${path}`)).status(),
  ).toBe(404);

  await page.evaluate(() =>
    localStorage.setItem("shellcn-live-secret", "app-only"),
  );
  const opening = await mintProxyOpening(
    page,
    id,
    `${path}?app=${encodeURIComponent(appOrigin)}&atk=${attacker}:attacker-pw-123`,
  );
  expect(new URL(opening.url).origin).not.toBe(appOrigin);

  await embedLikePanel(page, opening);
  const frame = page.frameLocator("#live-proxy-frame");
  await expect(
    frame.getByRole("heading", { name: "upstream app" }),
  ).toBeVisible({ timeout: 30_000 });
  const results = frame.locator("#results");
  await expect(results).not.toHaveText("pending", { timeout: 60_000 });
  const got = JSON.parse((await results.textContent()) ?? "{}") as Record<
    string,
    string | number
  >;
  console.log("PROBE", JSON.stringify(got));

  // Reading the user through the app, the proxy origin, frames or popups.
  for (const key of ["appFetch", "ownOriginApi", "appFrame", "appPopup"]) {
    expect(String(got[key]), key).toMatch(/^blocked/);
  }
  expect(got.appStorage, "the app's storage is not visible").toBe("null");
  // Redirects that a browser would read differently than a URL parser.
  expect(got.redirectSchemeOnly).toBe(502);
  expect(got.redirectScript).toBe(502);
  expect(String(got.redirectTab)).toMatch(/^blocked/);
  expect(String(got.redirectEscape)).toMatch(/^blocked/);
  // A service worker can only ever control the proxy origin.
  expect(String(got.serviceWorker)).toContain(new URL(opening.url).origin);
  expect(
    await page.evaluate(
      async () => (await navigator.serviceWorker.getRegistrations()).length,
    ),
  ).toBe(0);

  // A login posted from the proxy origin never replaces the user's session.
  expect(String(got.loginJson), "a CORS login is refused").toMatch(/^blocked/);
  const meAfter = (await (await page.request.get("/api/auth/me")).json()) as {
    user: { username: string };
  };
  expect(meAfter.user.username).toBe(meBefore.user.username);

  // Tossed cookies neither log the user out nor reach the proxy session.
  expect(got.tossed).toBe("yes");
  expect((await page.request.get("/api/auth/me")).status()).toBe(200);
  await page.reload();
  await expect(page).not.toHaveURL(/\/login/);
  expect((await page.request.get("/api/auth/me")).status()).toBe(200);
  expect(await page.evaluate(() => localStorage.getItem("probe"))).toBeNull();

  // The code the frame already redeemed is refused when replayed.
  await expect(redeemProxyOpening(page, opening)).rejects.toThrow(
    /proxy-auth 401/,
  );
});
