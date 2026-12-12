import { docker, targetContainer } from "../docker";
import { snap } from "../snap";
import { expect, grid, main, openTreeItem, test } from "../smoke";

test("swarm: the service detail shows the live replica count the list shows", async ({
  page,
  connectLive,
}) => {
  const engine = docker(
    "exec",
    targetContainer("docker"),
    "docker",
    "service",
    "ls",
    "--filter",
    "name=live-svc",
    "--format",
    "{{.Replicas}}",
  );
  expect(engine).toBe("2/2");

  await connectLive("swarm");
  await openTreeItem(page, "Services");
  const listRow = grid(page)
    .getByRole("row")
    .filter({ hasText: "live-svc" })
    .first();
  await expect(listRow).toContainText(engine, { timeout: 20_000 });
  await listRow.getByText("live-svc", { exact: true }).click();
  await expect(
    main(page).getByText(engine, { exact: true }).first(),
  ).toBeVisible({
    timeout: 20_000,
  });
  await expect(main(page).getByText("0/2", { exact: true })).toHaveCount(0);
  await snap(page, "swarm-service-detail");
});
