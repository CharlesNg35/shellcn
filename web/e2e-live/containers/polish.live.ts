import { docker, targetContainer } from "../docker";
import { expect, expectRow, main, openTreeItem, test } from "../smoke";
import { snap, snapOverlay } from "../snap";

const engine = targetContainer("docker");

for (const width of [1440, 1024]) {
  test(`docker polish at ${width}: overview cards, container columns, prune confirm`, async ({
    page,
    connectLive,
  }) => {
    docker(
      "exec",
      engine,
      "sh",
      "-c",
      "docker volume rm live-polish >/dev/null 2>&1; docker volume create live-polish >/dev/null",
    );
    // Connect at the default width: narrow layouts collapse the sidebar that
    // holds "Add connection".
    await connectLive("docker");
    await page.setViewportSize({ width, height: 900 });
    await openTreeItem(page, "Overview");
    const overview = main(page);
    await expect(overview.getByText("Build cache").first()).toBeVisible({
      timeout: 30_000,
    });
    await expect(overview.getByText(/API version/i).first()).toBeVisible();
    await snap(page, `overview-${width}`);
    const disk = overview.getByRole("region", { name: "Disk usage" });
    await disk.scrollIntoViewIfNeeded();
    await expect(disk.getByText("Reclaimable %")).toBeVisible();
    await snap(page, `overview-disk-${width}`);

    await openTreeItem(page, "Containers");
    await expectRow(page, "live-logger");
    await snap(page, `containers-${width}`);

    await openTreeItem(page, "Volumes");
    await expectRow(page, "live-polish");
    await main(page).getByRole("button", { name: "Prune unused" }).click();
    const dialog = page.getByRole("dialog");
    await expect(dialog.getByText(/will be freed$/)).toBeVisible({
      timeout: 20_000,
    });
    await expect(dialog.getByText("live-polish")).toBeVisible();
    await snapOverlay(page, `volume-prune-confirm-${width}`);
    await dialog.getByRole("button", { name: "Cancel" }).click();
    await expect(dialog).toHaveCount(0);
    docker("exec", engine, "docker", "volume", "rm", "live-polish");
  });
}
