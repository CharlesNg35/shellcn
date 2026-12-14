import { expect, test } from "../smoke";
import {
  connectionId,
  deployNginx,
  mintProxyOpening,
  removeNginx,
} from "./proxy";

const name = "shellcn-live-handshake";

const conf = `server {
  listen 80;
  location / {
    default_type text/html;
    return 200 "<h1>handshake target</h1>";
  }
}`;

test.afterAll(() => removeNginx(name));

test("a proxy link alone signs nobody in, and a new tab loses its opener", async ({
  page,
  connectLive,
}) => {
  test.setTimeout(240_000);
  deployNginx(name, {}, conf);
  const conn = await connectLive("kubernetes");
  const id = await connectionId(page, conn.name);
  const path = `/pods/live/${name}/80/`;

  // An attacker's link, with or without their own code, opened top-level.
  const planted = await mintProxyOpening(page, id, path);
  const victim = await page.context().newPage();
  await victim.goto(planted.url);
  await expect(victim.locator("#note")).toContainText(
    "opened again from ShellCN",
    { timeout: 30_000 },
  );
  const withCode = await victim.goto(
    `${planted.url}&code=${encodeURIComponent(planted.code)}`,
  );
  expect(withCode?.status()).toBe(401);
  const proxyOrigin = new URL(planted.url).origin;
  expect(
    (await page.context().cookies(proxyOrigin)).filter((c) =>
      c.name.includes("shellcn_proxy"),
    ),
  ).toEqual([]);
  await victim.close();

  // The app opens a tab, hands it the code, and the tab drops its opener
  // before it loads the proxied app.
  const opening = await mintProxyOpening(page, id, path);
  const [tab] = await Promise.all([
    page.context().waitForEvent("page"),
    page.evaluate((opening) => {
      const origin = new URL(opening.url).origin;
      const tab = window.open(opening.url, "_blank");
      window.addEventListener("message", (event) => {
        if (event.source !== tab || event.origin !== origin) return;
        tab?.postMessage(
          { type: "shellcn.proxy-auth.code", code: opening.code },
          origin,
        );
      });
    }, opening),
  ]);
  await expect(
    tab.getByRole("heading", { name: "handshake target" }),
  ).toBeVisible({ timeout: 30_000 });
  expect(new URL(tab.url()).pathname).toBe(
    `/api/connections/${encodeURIComponent(id)}/proxy${path}`,
  );
  expect(await tab.evaluate(() => window.opener)).toBeNull();
  await tab.close();
});
