import { execSync } from "node:child_process";
import { docker, targetContainer } from "../docker";
import { snap } from "../snap";
import { expect, expectRow, grid, main, openTreeItem, test } from "../smoke";
import {
  expectShellPrints,
  typeInTerminal,
  waitConnected,
} from "../terminal-helpers";

test("podman smoke: lists seeded containers and pods through an agent", async ({
  page,
  connectLive,
}) => {
  await connectLive("podman");
  await openTreeItem(page, "Containers");
  await expectRow(page, "live-logger");
  await expectRow(page, "live-stopped");

  await openTreeItem(page, "Pods");
  await expectRow(page, "live-pod");
});

test("a podman container's Exec tab opens a working shell", async ({
  page,
  connectLive,
}) => {
  await connectLive("podman");
  await openTreeItem(page, "Containers");
  await expectRow(page, "live-idle");
  await grid(page)
    .getByRole("row")
    .filter({ hasText: "live-idle" })
    .first()
    .getByRole("gridcell")
    .nth(1)
    .click();
  await main(page).getByRole("tab", { name: "Exec" }).click();
  await waitConnected(page);

  await typeInTerminal(page, "echo podman-$((40+2))");
  await expectShellPrints(page, "podman-42");
  await snap(page, "podman-exec");
});

test("the Podman shell in the header runs podman against this connection", async ({
  page,
  connectLive,
}) => {
  // The nested engine cannot reach registries (its DNS is blocked), so it is
  // given the CLI image the way an air-gapped host is: loaded by hand, from
  // the image the target itself runs.
  test.setTimeout(600_000);
  const target = targetContainer("podman");
  const cli = "quay.io/podman/stable:v6";
  const host = docker("inspect", "--format", "{{.Config.Image}}", target);
  execSync(`docker save ${host} | docker exec -i ${target} podman load -q`, {
    stdio: ["ignore", "ignore", "pipe"],
    timeout: 480_000,
  });
  docker("exec", target, "podman", "tag", host, cli);
  await connectLive("podman");
  await main(page)
    .getByRole("button", { name: /Podman shell/i })
    .first()
    .click();
  await page
    .getByRole("dialog", { name: "Podman shell" })
    .getByRole("button", { name: "Podman shell" })
    .click();
  await expect(page.locator('[data-test="terminal-status"]')).toHaveText(
    "Connected",
    { timeout: 60_000 },
  );

  // A container only the connection's engine has proves the CLI is its client.
  await typeInTerminal(
    page,
    "echo found-$(podman ps -a --format '{{.Names}}' | grep -c '^live-stopped$')",
  );
  await expectShellPrints(page, "found-1");
  await snap(page, "podman-engine-shell");
});
