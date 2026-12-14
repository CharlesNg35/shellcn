import { kubeconfig } from "../connections";
import { docker, targetContainer } from "../docker";
import { createConnection, openConnection, uniqueName } from "../fixtures";
import { snap } from "../snap";
import {
  expandTree,
  expect,
  expectRow,
  main,
  openTreeItem,
  test,
} from "../smoke";

const NS = uniqueName("ctxsw");
const SA = "no-access";

function kubectl(...args: string[]): string {
  return docker("exec", targetContainer("k3s"), "kubectl", ...args);
}

// The live kubeconfig plus a "restricted" context on the same cluster whose
// user is a ServiceAccount with no RBAC: what it reaches is visibly different.
function twoContextKubeconfig(): string {
  const token = kubectl("-n", NS, "create", "token", SA).trim();
  return kubeconfig()
    .replace(
      /^contexts:\n/m,
      "contexts:\n- context:\n    cluster: default\n    user: no-access\n  name: restricted\n",
    )
    .replace(
      /^users:\n/m,
      `users:\n- name: no-access\n  user:\n    token: ${token}\n`,
    );
}

test.beforeAll(() => {
  kubectl("create", "namespace", NS);
  kubectl("-n", NS, "create", "serviceaccount", SA);
});

test.afterAll(() => {
  kubectl("delete", "namespace", NS, "--wait=false");
});

test("switching kubeconfig contexts from the header reaches that context's cluster and user", async ({
  page,
  issues,
}) => {
  test.setTimeout(180_000);
  // The restricted context's list is refused by the API server: the scenario.
  issues.allow(/status of 403 \(Forbidden\)/);
  const raw = twoContextKubeconfig();

  const locked = uniqueName("k8s-one-ctx");
  await createConnection(page, "Kubernetes", locked, { kubeconfig: raw });
  await openConnection(page, locked);
  await expect(
    main(page).getByRole("button", { name: "Disconnect" }),
  ).toBeVisible({ timeout: 30_000 });
  await expect(page.getByRole("combobox", { name: "Namespace" })).toBeVisible();
  await expect(page.getByRole("combobox", { name: "Context" })).toHaveCount(0);

  const name = uniqueName("k8s-ctx");
  await createConnection(page, "Kubernetes", name, {
    kubeconfig: raw,
    context_switching: { toggle: true },
  });
  await openConnection(page, name);
  await expect(
    main(page).getByRole("button", { name: "Disconnect" }),
  ).toBeVisible({ timeout: 30_000 });
  const picker = page.getByRole("combobox", { name: "Context" });
  await expect(picker).toContainText("Connection's context", {
    timeout: 20_000,
  });

  await expandTree(page, ["Workloads"]);
  await openTreeItem(page, "Pods");
  await expectRow(page, "live-web");

  await picker.click();
  await page.getByRole("option", { name: "restricted", exact: true }).click();
  await expect(picker).toContainText("restricted");
  await expect(
    main(page)
      .getByText(/forbidden/i)
      .first(),
  ).toBeVisible({ timeout: 30_000 });
  await snap(page, "context-restricted");

  await picker.click();
  await page
    .getByRole("option", { name: "Connection's context", exact: true })
    .click();
  await expectRow(page, "live-web");
  // The refusals belonged to the other context: one toast, gone on switching.
  await expect(page.getByText("Not allowed")).toHaveCount(0);
  await snap(page, "context-back");
});
