import { docker, targetContainer } from "../docker";
import { uniqueName } from "../fixtures";
import { snap } from "../snap";
import { expandTree, expect, grid, main, openTreeItem, test } from "../smoke";

const NS = uniqueName("wend");
const POD = uniqueName("after");

function kubectl(...args: string[]): string {
  return docker("exec", targetContainer("k3s"), "kubectl", ...args);
}

test.beforeAll(() => {
  kubectl("create", "namespace", NS);
});

test.afterAll(() => {
  kubectl("delete", "namespace", NS, "--wait=false");
});

test("a refused live watch says live updates stopped, and Reconnect resumes them", async ({
  page,
  connectLive,
  issues,
}) => {
  test.setTimeout(180_000);
  // The refused ticket is the scenario under test.
  issues.allow(/status of 403 \(Forbidden\)/);
  await connectLive("kubernetes");

  const refuseWatch = async (route: import("@playwright/test").Route) => {
    const body = route.request().postDataJSON() as { routeId?: string };
    if (!body?.routeId?.endsWith(".watch")) return route.fallback();
    return route.fulfill({
      status: 403,
      contentType: "application/json",
      body: JSON.stringify({
        error: "forbidden: access to this connection ended",
      }),
    });
  };
  await page.route("**/api/connections/*/tickets", refuseWatch);

  await expandTree(page, ["Workloads"]);
  await openTreeItem(page, "Pods");
  const bar = main(page).locator("[data-test=watch-ended]");
  await expect(bar).toBeVisible({ timeout: 30_000 });
  await expect(bar.locator("[data-test=stream-status-label]")).toHaveText(
    "Live updates stopped",
  );
  // The view's tab no longer reads as live while its watch is down.
  await expect(page.locator("[data-test=tab-live-stopped]")).toHaveCount(1);
  await expect(page.locator("[data-test=tab-live]")).toHaveCount(0);
  await snap(page, "watch-ended-bar");

  await page.unroute("**/api/connections/*/tickets", refuseWatch);
  await bar.getByRole("button", { name: "Reconnect" }).click();
  await expect(bar).toHaveCount(0);
  await expect(page.locator("[data-test=tab-live]")).toHaveCount(1);
  await expect(page.locator("[data-test=tab-live-stopped]")).toHaveCount(0);

  await main(page).getByPlaceholder("Filter…").fill(POD);
  kubectl(
    "-n",
    NS,
    "run",
    POD,
    "--image=registry.invalid/none:1",
    "--restart=Never",
  );
  await expect(
    grid(page).getByRole("row").filter({ hasText: POD }).first(),
  ).toBeVisible({ timeout: 60_000 });
  await snap(page, "watch-ended-reconnected");
});
