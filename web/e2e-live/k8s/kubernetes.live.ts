import { snap } from "../snap";
import {
  expandTree,
  expectRow,
  grid,
  main,
  openTreeItem,
  test,
} from "../smoke";
import {
  expectShellPrints,
  typeInTerminal,
  waitConnected,
} from "../terminal-helpers";

test("kubernetes smoke: lists seeded namespaces and deployments", async ({
  page,
  connectLive,
}) => {
  await connectLive("kubernetes");
  await openTreeItem(page, "Namespaces");
  await expectRow(page, "live");

  await expandTree(page, ["Workloads"]);
  await openTreeItem(page, "Deployments");
  await expectRow(page, "live-web");
});

test("a pod's Shell tab execs into its container", async ({
  page,
  connectLive,
}) => {
  await connectLive("kubernetes");
  await expandTree(page, ["Workloads"]);
  await openTreeItem(page, "Pods");
  await expectRow(page, "live-web");
  await grid(page)
    .getByRole("row")
    .filter({ hasText: "live-web" })
    .first()
    .getByRole("gridcell")
    .nth(1)
    .click();
  await main(page).getByRole("tab", { name: "Shell", exact: true }).click();
  await waitConnected(page);

  await typeInTerminal(page, "echo pod-$((40+2))");
  await expectShellPrints(page, "pod-42");
  await snap(page, "k8s-pod-shell");
});
