import { gzipSync } from "node:zlib";
import type { Page } from "@playwright/test";
import { docker, targetContainer } from "../docker";
import { uniqueName } from "../fixtures";
import { snap, snapCurrent } from "../snap";
import {
  confirmTypedName,
  expandTree,
  expect,
  grid,
  main,
  openTreeItem,
  test,
} from "../smoke";

const NS = uniqueName("helm");
const RELEASE = uniqueName("demo");
const CM = `${RELEASE}-cm`;

function kubectl(...args: string[]): string {
  return docker("exec", targetContainer("k3s"), "kubectl", ...args);
}

function manifest(color: string): string {
  return [
    "---",
    "# Source: demo/templates/configmap.yaml",
    "apiVersion: v1",
    "kind: ConfigMap",
    "metadata:",
    `  name: ${CM}`,
    "  labels:",
    "    app.kubernetes.io/managed-by: Helm",
    "  annotations:",
    `    meta.helm.sh/release-name: ${RELEASE}`,
    `    meta.helm.sh/release-namespace: ${NS}`,
    "data:",
    `  color: ${color}`,
    "",
  ].join("\n");
}

// Stores one revision the way Helm does: a release Secret holding
// base64(gzip(release JSON)), labelled with its name, version and status.
function storeRevision(
  version: number,
  status: string,
  color: string,
  at: string,
): void {
  const release = {
    name: RELEASE,
    namespace: NS,
    version,
    info: {
      first_deployed: "2026-12-01T10:00:00Z",
      last_deployed: at,
      status,
      description: version === 1 ? "Install complete" : "Upgrade complete",
    },
    chart: {
      metadata: {
        apiVersion: "v2",
        name: "demo",
        version: `0.${version}.0`,
        appVersion: `1.${version}`,
      },
      templates: [],
      values: { color: "white" },
    },
    config: { color, db: { user: "app", password: `pw-${color}` } },
    manifest: manifest(color),
  };
  const payload = gzipSync(JSON.stringify(release)).toString("base64");
  const secret = `sh.helm.release.v1.${RELEASE}.v${version}`;
  kubectl(
    "-n",
    NS,
    "create",
    "secret",
    "generic",
    secret,
    "--type=helm.sh/release.v1",
    `--from-literal=release=${payload}`,
  );
  kubectl(
    "-n",
    NS,
    "label",
    "secret",
    secret,
    "owner=helm",
    `name=${RELEASE}`,
    `status=${status}`,
    `version=${version}`,
  );
}

function liveColor(): string {
  return kubectl(
    "-n",
    NS,
    "get",
    "configmap",
    CM,
    "-o",
    "jsonpath={.data.color}",
  ).trim();
}

function row(page: Page, text: string | RegExp) {
  return grid(page).getByRole("row").filter({ hasText: text }).first();
}

test.beforeAll(() => {
  kubectl("create", "namespace", NS);
  storeRevision(1, "superseded", "red", "2026-12-01T10:00:00Z");
  storeRevision(2, "deployed", "blue", "2026-12-02T10:00:00Z");
  kubectl("-n", NS, "create", "configmap", CM, "--from-literal=color=blue");
  kubectl(
    "-n",
    NS,
    "label",
    "configmap",
    CM,
    "app.kubernetes.io/managed-by=Helm",
  );
  kubectl(
    "-n",
    NS,
    "annotate",
    "configmap",
    CM,
    `meta.helm.sh/release-name=${RELEASE}`,
    `meta.helm.sh/release-namespace=${NS}`,
  );
});

test.afterAll(() => {
  kubectl("delete", "namespace", NS, "--wait=false");
});

test("a Helm release shows its values and history, and rolls back to an earlier revision behind a typed confirm", async ({
  page,
  connectLive,
}) => {
  test.setTimeout(180_000);
  await connectLive("kubernetes");
  await expandTree(page, ["Helm"]);
  await openTreeItem(page, "Releases");
  await expect(row(page, RELEASE)).toBeVisible({ timeout: 30_000 });
  await row(page, RELEASE).click();

  await main(page).getByRole("tab", { name: "Values", exact: true }).click();
  await expect(main(page).getByText("color: blue")).toBeVisible({
    timeout: 20_000,
  });
  await expect(main(page).getByText('"content"')).toHaveCount(0);
  const values = main(page).getByRole("textbox", { name: "Code editor" });
  await expect(values).toContainText("password: '********'");
  await expect(values).toContainText("user: app");
  await expect(values).not.toContainText("pw-blue");
  await snap(page, "helm-values");

  await main(page).getByRole("button", { name: "Reveal values" }).click();
  const confirm = page.getByRole("dialog", {
    name: new RegExp(`^Reveal values ${RELEASE}`),
  });
  await expect(confirm).toContainText("audit log");
  await snapCurrent(page, "helm-reveal-confirm");
  await confirm.getByRole("button", { name: "Reveal values" }).click();
  const revealed = page.getByRole("dialog", {
    name: `${RELEASE} · Reveal values`,
    exact: true,
  });
  await expect(
    revealed.getByRole("textbox", { name: "Code editor" }),
  ).toContainText("password: pw-blue", { timeout: 20_000 });
  await snapCurrent(page, "helm-values-revealed");
  await page.keyboard.press("Escape");
  await expect(revealed).toBeHidden();

  await main(page).getByRole("tab", { name: "History", exact: true }).click();
  await expect(row(page, "demo-0.2.0")).toBeVisible({ timeout: 20_000 });
  await expect(row(page, "demo-0.1.0")).toBeVisible();
  await snap(page, "helm-history");

  await row(page, "demo-0.1.0").click();
  await main(page)
    .getByRole("button", { name: "Roll back", exact: true })
    .click();
  await expect(page.getByRole("dialog").last()).toContainText(
    `Roll back ${RELEASE} to revision 1`,
  );
  await snapCurrent(page, "helm-rollback-confirm");
  await confirmTypedName(page);

  await expect.poll(liveColor, { timeout: 30_000 }).toBe("red");
  await expect(row(page, "Rollback to 1")).toBeVisible({ timeout: 30_000 });
  await snap(page, "helm-history-after-rollback");
});
