import { expect, test } from "../smoke";
import {
  connectionId,
  csrfToken,
  deployNginx,
  mintProxyOpening,
  openProxyURL,
  redeemProxyOpening,
  removeNginx,
} from "./proxy";

const name = "shellcn-live-cookie-echo";

// A hostile workload that reports every credential it is sent and tries to
// plant its own gateway session cookies.
const conf = `server {
  listen 80;
  location / {
    default_type text/plain;
    add_header Set-Cookie "shellcn_session=evil; Path=/" always;
    add_header Set-Cookie "__Host-shellcn_session=evil; Path=/; Secure" always;
    add_header Set-Cookie "=shellcn_session=evil; Path=/" always;
    add_header Set-Cookie "shellcn_proxy=evil; Path=/" always;
    return 200 "cookie=[$http_cookie] csrf=[$http_x_csrf_token]";
  }
}`;

test.afterAll(() => removeNginx(name));

test("proxied workloads never receive or replace ShellCN credentials", async ({
  page,
  connectLive,
}) => {
  test.setTimeout(240_000);
  deployNginx(name, {}, conf);
  const conn = await connectLive("kubernetes");
  const id = await connectionId(page, conn.name);
  const path = `/pods/live/${name}/80/`;

  const opening = await mintProxyOpening(page, id, path);
  const proxyOrigin = new URL(opening.url).origin;
  await page
    .context()
    .addCookies([
      { name: "app_sid", value: "upstream-own", url: `${proxyOrigin}/` },
    ]);

  const viaApi = await page.request.get(
    await redeemProxyOpening(page, opening),
    {
      headers: { "X-CSRF-Token": await csrfToken(page) },
    },
  );
  expect(viaApi.status()).toBe(200);
  const seen = await viaApi.text();
  expect(seen).toContain("app_sid=upstream-own");
  expect(seen).not.toContain("shellcn_");
  expect(seen).toContain("csrf=[]");

  await page.goto(await openProxyURL(page, id, path));
  const navigated = (await page.locator("body").textContent()) ?? "";
  expect(navigated).toContain("cookie=[");
  expect(navigated).not.toContain("shellcn_");

  const jar = await page.context().cookies();
  expect(jar.filter((c) => c.value.includes("evil"))).toEqual([]);
  expect((await page.request.get("/api/auth/me")).status()).toBe(200);
});
