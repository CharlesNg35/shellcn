import {
  mkdtempSync,
  readdirSync,
  readFileSync,
  rmSync,
  statSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { build } from "vite";
import { expect, test } from "../smoke";
import {
  connectionId,
  deployNginx,
  embedLikePanel,
  mintProxyOpening,
  removeNginx,
} from "./proxy";

const name = "shellcn-live-proxy-spa";

const conf = `server {
  listen 80;
  root /usr/share/nginx/html;
  location = /api/ping {
    default_type application/json;
    return 200 '{"pong":true}';
  }
  location / { try_files $uri /index.html; }
}`;

async function buildSpa(): Promise<Record<string, string>> {
  const out = mkdtempSync(join(tmpdir(), "shellcn-live-spa-"));
  try {
    await build({
      root: fileURLToPath(new URL("./spa", import.meta.url)),
      configFile: false,
      logLevel: "warn",
      build: { outDir: out, emptyOutDir: true },
    });
    const files: Record<string, string> = {};
    const walk = (dir: string): void => {
      for (const entry of readdirSync(dir)) {
        const full = join(dir, entry);
        if (statSync(full).isDirectory()) walk(full);
        else files[relative(out, full)] = readFileSync(full, "utf8");
      }
    };
    walk(out);
    return files;
  } finally {
    rmSync(out, { recursive: true, force: true });
  }
}

test.afterAll(() => removeNginx(name));

test("a real Vite SPA runs inside the web proxy panel", async ({
  page,
  connectLive,
}) => {
  test.setTimeout(300_000);
  const files = await buildSpa();
  expect(Object.keys(files).some((f) => f.startsWith("assets/"))).toBe(true);
  deployNginx(name, files, conf);
  const conn = await connectLive("kubernetes");
  const id = await connectionId(page, conn.name);

  await embedLikePanel(
    page,
    await mintProxyOpening(page, id, `/pods/live/${name}/80/`),
  );
  const frame = page.frameLocator("#live-proxy-frame");
  await expect(frame.getByRole("heading", { name: "proxied spa" })).toBeVisible(
    { timeout: 30_000 },
  );
  await expect(frame.locator("#module")).toHaveText("module ok");
  await expect(frame.locator("#fetch")).toHaveText("pong");
  await expect(frame.locator("#storage")).toHaveText("kept");
  await expect(frame.locator("#sw")).toHaveText("from-sw", {
    timeout: 30_000,
  });
  await page.screenshot({
    path: test.info().outputPath("spa-in-panel.png"),
  });
  expect(await page.evaluate(() => localStorage.getItem("spa"))).toBeNull();
});
