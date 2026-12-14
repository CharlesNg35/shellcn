import { liveShot } from "../screens";
import {
  expandTree,
  expect,
  expectRow,
  main,
  openTreeItem,
  test,
} from "../smoke";
import {
  shots,
  detailHeader,
  solidButtons,
  expectHeaderClear,
  openRow,
} from "../consistency-helpers";

test("kubernetes: labelled header actions, owner and node links, privileged debug confirm", async ({
  page,
  connectLive,
}) => {
  await page.setViewportSize({ width: 1920, height: 900 });
  await connectLive("kubernetes");
  await expect(
    main(page).getByRole("button", { name: "Cluster Shell" }),
  ).toHaveText("Cluster Shell");
  await expect(
    main(page).getByRole("button", { name: "Apply YAML" }),
  ).toHaveText("Apply YAML");
  await expectHeaderClear(page);
  for (const width of [1280, 1024]) {
    await page.setViewportSize({ width, height: 900 });
    await expectHeaderClear(page);
    await liveShot(page, `k8s-connection-header-${width}`);
  }
  await page.setViewportSize({ width: 1280, height: 900 });

  await expandTree(page, ["Workloads"]);
  await openTreeItem(page, "Pods");
  await expectRow(page, "live-web");
  await openRow(page, "live-web");
  const debug = detailHeader(page).getByRole("button", { name: "Debug" });
  await expect(debug).toBeVisible({ timeout: 20_000 });
  expect(await solidButtons(detailHeader(page))).toEqual([]);
  await expect(
    main(page).getByRole("button", { name: /^Open ReplicaSet\/live-web-/ }),
  ).toBeVisible({ timeout: 20_000 });
  await shots(page, "k8s-pod-overview");

  await debug.click();
  const dialog = page.getByRole("dialog");
  const confirm = dialog.getByRole("button", { name: "Debug", exact: true });
  await expect(confirm).toHaveAttribute("data-p-severity", "danger");
  await expect(confirm).toBeDisabled();
  await expect(dialog.getByText(/Type .* to confirm/)).toBeVisible();
  await shots(page, "k8s-pod-debug-confirm");
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(dialog).toBeHidden();

  await main(page)
    .getByRole("button", { name: /^Open ReplicaSet\/live-web-/ })
    .click();
  await expect(detailHeader(page).getByRole("heading")).toContainText(
    "live-web-",
    { timeout: 20_000 },
  );
  await shots(page, "k8s-replicaset-from-owner-link");
});
