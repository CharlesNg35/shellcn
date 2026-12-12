import { docker, targetContainer } from "../docker";
import { snap } from "../snap";
import { expect, main, test } from "../smoke";

test("redis: the overview shows the server role INFO reports", async ({
  page,
  connectLive,
}) => {
  const info = docker(
    "exec",
    targetContainer("redis"),
    "redis-cli",
    "info",
    "replication",
  );
  const role = /role:(\w+)/.exec(info)?.[1];
  expect(role).toBe("master");

  await connectLive("redis");
  const summary = main(page).getByText("Server summary");
  await expect(summary).toBeVisible({ timeout: 20_000 });
  const roleField = main(page)
    .getByText("Role", { exact: true })
    .first()
    .locator("xpath=..");
  await expect(roleField).toContainText(role!);
  await snap(page, "redis-overview-role");
});
