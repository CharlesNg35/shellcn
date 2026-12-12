import { execFileSync } from "node:child_process";
import { docker, targetContainer } from "../docker";
import { expect, test } from "../smoke";

const name = "shellcn-live-cookie-echo";

function kubectl(input: string | null, ...args: string[]): string {
  return execFileSync(
    "docker",
    ["exec", "-i", targetContainer("k3s"), "kubectl", ...args],
    { input: input ?? undefined, encoding: "utf8", timeout: 180_000 },
  );
}

// A hostile workload that reports every credential it is sent and tries to
// plant its own gateway session cookie.
function deployEcho(): void {
  kubectl(
    `apiVersion: v1
kind: ConfigMap
metadata: { name: ${name}, namespace: live }
data:
  default.conf: |
    server {
      listen 80;
      location / {
        default_type text/plain;
        add_header Set-Cookie "shellcn_session=evil; Path=/" always;
        add_header Set-Cookie "__Host-shellcn_session=evil; Path=/; Secure" always;
        return 200 "cookie=[$http_cookie] csrf=[$http_x_csrf_token]";
      }
    }
---
apiVersion: v1
kind: Pod
metadata: { name: ${name}, namespace: live }
spec:
  containers:
    - name: web
      image: nginx:1.27-alpine
      ports: [{ containerPort: 80 }]
      volumeMounts: [{ name: conf, mountPath: /etc/nginx/conf.d }]
  volumes: [{ name: conf, configMap: { name: ${name} } }]
`,
    "apply",
    "-f",
    "-",
  );
  kubectl(
    null,
    "-n",
    "live",
    "wait",
    "--for=condition=Ready",
    `pod/${name}`,
    "--timeout=150s",
  );
}

test.afterAll(() => {
  docker(
    "exec",
    targetContainer("k3s"),
    "kubectl",
    "-n",
    "live",
    "delete",
    "pod,configmap",
    name,
    "--ignore-not-found",
    "--wait=false",
  );
});

test("proxied workloads never receive or replace the ShellCN session", async ({
  page,
  connectLive,
}) => {
  test.setTimeout(240_000);
  deployEcho();
  const conn = await connectLive("kubernetes");
  const listed = await page.request.get("/api/connections");
  const body = (await listed.json()) as
    | Array<{ id: string; name: string }>
    | { items: Array<{ id: string; name: string }> };
  const id = (Array.isArray(body) ? body : body.items).find(
    (c) => c.name === conn.name,
  )?.id;
  expect(id).toBeTruthy();
  const proxied = `/api/connections/${id}/proxy/pods/live/${name}/80/`;

  const cookies = await page.context().cookies();
  expect(cookies.map((c) => c.name)).toContain("shellcn_session");
  const me = (await (await page.request.get("/api/auth/me")).json()) as {
    csrf?: string;
    csrfToken?: string;
  };

  await page.context().addCookies([
    {
      name: "app_sid",
      value: "upstream-own",
      url: new URL("/", page.url()).href,
    },
  ]);
  const viaApi = await page.request.get(proxied, {
    headers: { "X-CSRF-Token": me.csrfToken ?? me.csrf ?? "csrf-probe" },
  });
  expect(viaApi.status()).toBe(200);
  const seen = await viaApi.text();
  expect(seen).toContain("app_sid=upstream-own");
  expect(seen).not.toContain("shellcn_session");
  expect(seen).toContain("csrf=[]");

  await page.goto(proxied);
  const navigated = (await page.locator("body").textContent()) ?? "";
  expect(navigated).toContain("cookie=[");
  expect(navigated).not.toContain("shellcn_session");

  const jar = await page.context().cookies();
  expect(jar.filter((c) => c.value === "evil")).toEqual([]);
  expect((await page.request.get("/api/auth/me")).status()).toBe(200);
});
