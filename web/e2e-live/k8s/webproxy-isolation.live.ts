import { execFileSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { docker, targetContainer } from "../docker";
import { expect, test } from "../smoke";

const probe = readFileSync(
  fileURLToPath(new URL("./webproxy-probe.html", import.meta.url)),
  "utf8",
);
const name = "shellcn-live-proxy-probe";

function kubectl(input: string | null, ...args: string[]): string {
  return execFileSync(
    "docker",
    ["exec", "-i", targetContainer("k3s"), "kubectl", ...args],
    { input: input ?? undefined, encoding: "utf8", timeout: 180_000 },
  );
}

function deployProbe(): void {
  const page = probe
    .split("\n")
    .map((line) => `    ${line}`)
    .join("\n");
  kubectl(
    `apiVersion: v1
kind: ConfigMap
metadata: { name: ${name}, namespace: live }
data:
  index.html: |
${page}
---
apiVersion: v1
kind: Pod
metadata: { name: ${name}, namespace: live }
spec:
  containers:
    - name: web
      image: nginx:1.27-alpine
      ports: [{ containerPort: 80 }]
      volumeMounts: [{ name: page, mountPath: /usr/share/nginx/html }]
  volumes: [{ name: page, configMap: { name: ${name} } }]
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

test("proxied workload pages cannot use the ShellCN session", async ({
  page,
  connectLive,
}) => {
  test.setTimeout(240_000);
  deployProbe();
  const conn = await connectLive("kubernetes");
  const listed = await page.request.get("/api/connections");
  const body = (await listed.json()) as
    | Array<{ id: string; name: string }>
    | { items: Array<{ id: string; name: string }> };
  const id = (Array.isArray(body) ? body : body.items).find(
    (c) => c.name === conn.name,
  )?.id;
  expect(id).toBeTruthy();

  const upstream = await page.context().newPage();
  await upstream.goto(`/api/connections/${id}/proxy/pods/live/${name}/80/`);
  await expect(
    upstream.getByRole("heading", { name: "upstream app" }),
  ).toBeVisible();

  await expect(upstream.locator("pre", { hasText: "pending" })).toHaveCount(0, {
    timeout: 20_000,
  });
  console.log("PROBE", await upstream.locator("pre").allTextContents());
  for (const vector of ["fetch", "frame", "popup"]) {
    const out = upstream.locator(`#${vector}`);
    await expect(out, `${vector} must not reach the API`).toContainText(
      "blocked",
    );
  }
  await upstream.close();
});
