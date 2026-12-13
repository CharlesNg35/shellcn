import { docker, targetContainer } from "../docker";
import { uniqueName } from "../fixtures";
import { snap } from "../snap";
import { expect, grid, main, openTreeItem, test } from "../smoke";

const NS = uniqueName("evwarn");
const POD = uniqueName("nopull");

function kubectl(...args: string[]): string {
  return docker("exec", targetContainer("k3s"), "kubectl", ...args);
}

// A pod whose image can't be pulled emits both kinds of event: Normal
// (Scheduled, Pulling) and Warning (Failed, BackOff).
function unpullablePod(name: string): void {
  kubectl(
    "-n",
    NS,
    "run",
    name,
    "--image=registry.invalid/none:1",
    "--restart=Never",
  );
}

test.beforeAll(() => {
  kubectl("create", "namespace", NS);
  unpullablePod(`${POD}-a`);
});

test.afterAll(() => {
  kubectl("delete", "namespace", NS, "--wait=false");
});

test("Events can show warnings only, on the list and on its live updates", async ({
  page,
  connectLive,
}) => {
  test.setTimeout(180_000);
  await connectLive("kubernetes");
  await openTreeItem(page, "Events");
  await main(page).getByPlaceholder("Filter…").fill(POD);
  const rows = grid(page).getByRole("row");
  const scheduled = rows.filter({ hasText: "Scheduled" });
  const failed = rows.filter({ hasText: "Failed" });
  await expect(scheduled.first()).toBeVisible({ timeout: 60_000 });
  await expect(failed.first()).toBeVisible({ timeout: 90_000 });

  const toggle = main(page).getByRole("switch", { name: "Warnings only" });
  await toggle.check();
  await expect(scheduled).toHaveCount(0, { timeout: 20_000 });
  await expect(failed.first()).toBeVisible();

  unpullablePod(`${POD}-b`);
  const failedB = rows.filter({ hasText: `${POD}-b` });
  await expect(failedB.first()).toBeVisible({ timeout: 90_000 });
  await expect(rows.filter({ hasText: "Scheduled" })).toHaveCount(0);
  await snap(page, "events-warnings-only");

  await page.reload();
  await main(page)
    .getByRole("button", { name: "Connect", exact: true })
    .click();
  await openTreeItem(page, "Events");
  await expect(
    main(page).getByRole("switch", { name: "Warnings only" }),
  ).toBeChecked({ timeout: 30_000 });

  await main(page).getByRole("switch", { name: "Warnings only" }).uncheck();
  await main(page).getByPlaceholder("Filter…").fill(POD);
  await expect(scheduled.first()).toBeVisible({ timeout: 20_000 });
});
