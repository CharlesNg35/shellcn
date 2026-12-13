import { execFileSync } from "node:child_process";
import type { Page } from "@playwright/test";
import { docker, targetContainer } from "../docker";

export function kubectl(input: string | null, ...args: string[]): string {
  return execFileSync(
    "docker",
    ["exec", "-i", targetContainer("k3s"), "kubectl", ...args],
    { input: input ?? undefined, encoding: "utf8", timeout: 180_000 },
  );
}

function indent(text: string, by: string): string {
  return text
    .split("\n")
    .map((line) => by + line)
    .join("\n");
}

/**
 * Runs nginx in the `live` namespace serving `files` (relative paths) with
 * the given server block, and waits for it to be ready.
 */
export function deployNginx(
  name: string,
  files: Record<string, string>,
  conf: string,
): void {
  const keys = Object.keys(files);
  const data = keys
    .map((key, i) => `  f${i}: |\n${indent(files[key] ?? "", "    ")}\n`)
    .join("");
  const items = keys
    .map((key, i) => `          - { key: f${i}, path: "${key}" }`)
    .join("\n");
  const site = keys.length
    ? `
    - name: site
      configMap:
        name: ${name}
        items:
${items}`
    : `
    - name: site
      emptyDir: {}`;
  kubectl(
    `apiVersion: v1
kind: ConfigMap
metadata: { name: ${name}, namespace: live }
data:
${data}  default.conf: |
${indent(conf, "    ")}
---
apiVersion: v1
kind: Pod
metadata: { name: ${name}, namespace: live }
spec:
  containers:
    - name: web
      image: nginx:1.27-alpine
      ports: [{ containerPort: 80 }]
      volumeMounts:
        - { name: site, mountPath: /usr/share/nginx/html }
        - { name: conf, mountPath: /etc/nginx/conf.d }
  volumes:${site}
    - name: conf
      configMap:
        name: ${name}
        items: [{ key: default.conf, path: default.conf }]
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

export function removeNginx(name: string): void {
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
    // Wait for the pod to go: the next deploy of the same name (a repeated
    // spec) would otherwise patch a pod that is still terminating.
    "--grace-period=1",
    "--timeout=90s",
  );
}

export async function connectionId(page: Page, name: string): Promise<string> {
  const listed = await page.request.get("/api/connections");
  const body = (await listed.json()) as
    | Array<{ id: string; name: string }>
    | { items: Array<{ id: string; name: string }> };
  const id = (Array.isArray(body) ? body : body.items).find(
    (c) => c.name === name,
  )?.id;
  if (!id) throw new Error(`connection ${name} not found`);
  return id;
}

export async function csrfToken(page: Page): Promise<string> {
  const me = (await (await page.request.get("/api/auth/me")).json()) as {
    csrfToken?: string;
  };
  return me.csrfToken ?? "";
}

/** Mints the one-time link that opens a connection's proxy on its origin. */
export async function mintProxyLink(
  page: Page,
  id: string,
  path: string,
): Promise<string> {
  const res = await page.request.post(`/api/connections/${id}/proxy-session`, {
    headers: { "X-CSRF-Token": await csrfToken(page) },
    data: { path },
  });
  if (res.status() !== 200) {
    throw new Error(`proxy-session ${res.status()}: ${await res.text()}`);
  }
  return ((await res.json()) as { url: string }).url;
}

/** The sandbox the web proxy panel gives its iframe. */
export const PANEL_SANDBOX =
  "allow-scripts allow-same-origin allow-forms allow-modals";

/** Embeds a proxy link in the app page the way the web proxy panel does. */
export async function embedLikePanel(page: Page, src: string): Promise<void> {
  await page.evaluate(
    ({ src, sandbox }) => {
      const frame = document.createElement("iframe");
      frame.id = "live-proxy-frame";
      frame.setAttribute("sandbox", sandbox);
      frame.setAttribute("referrerpolicy", "no-referrer");
      frame.style.cssText =
        "position:fixed;inset:10%;width:80%;height:80%;z-index:9999;background:white";
      frame.src = src;
      document.body.appendChild(frame);
    },
    { src, sandbox: PANEL_SANDBOX },
  );
}
