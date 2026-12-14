import { docker, targetContainer } from "../docker";
import { live } from "../env";
import {
  createConnection,
  expect,
  openConnection,
  test,
  uniqueName,
} from "../fixtures";
import { pluginManifest, probeValue } from "../manifest";
import { createLiveConnection } from "../connections";
import { snap, snapOverlay } from "../snap";
import {
  closeFind,
  terminal,
  terminalFind,
  waitConnected,
} from "../terminal-helpers";

const ssh = live.targets.ssh;
const tunnelPort = 18080;
const tunnelPage = "tunnel-reached-from-the-ssh-server";

// The target image ships with AllowTcpForwarding no; jump hosts and web
// tunnels both need the server to open direct-tcpip channels. Only the
// listener is told to reload, so sessions of other specs keep running.
test.beforeAll(() => {
  docker(
    "exec",
    targetContainer("ssh"),
    "sh",
    "-c",
    "sed -i 's/^AllowTcpForwarding no/AllowTcpForwarding yes/' /config/sshd/sshd_config && pkill -HUP -f 'sshd.pam -D'",
  );
  // A one-page web app bound to the server's loopback, which only a tunnel
  // through the SSH server can reach. nc serves one connection at a time:
  // -N closes it once the page is sent, so the next request is not stuck.
  docker(
    "exec",
    "-d",
    targetContainer("ssh"),
    "sh",
    "-c",
    `body='<!doctype html><title>${tunnelPage}</title><h1>${tunnelPage}</h1>'; while true; do printf 'HTTP/1.1 200 OK\\r\\nContent-Type: text/html\\r\\nContent-Length: %s\\r\\nConnection: close\\r\\n\\r\\n%s' "\${#body}" "$body" | nc -N -w 2 -l -p ${tunnelPort}; done`,
  );
});

test("connects through a jump host and trusts the server's key on the first connect", async ({
  page,
}) => {
  const manifest = await pluginManifest(page.request, "ssh");
  const name = uniqueName("live-ssh-jump");
  // The jump host is the live SSH target; the server behind it is that
  // host's own sshd on loopback, which the gateway cannot dial itself.
  await createConnection(page, manifest.title, name, {
    host: "127.0.0.1",
    port: 2222,
    user: ssh.user,
    password: ssh.password,
    jump_enabled: { toggle: true },
    jump_host: ssh.host,
    jump_port: ssh.port,
    jump_host_key: probeValue(manifest, "jump_host_key"),
  });

  await openConnection(page, name);
  const main = page.getByRole("main");
  await expect(main.getByTestId("trust-challenge")).toContainText(
    "Verify the server host key",
    { timeout: 20_000 },
  );
  await snap(page, "jump-first-connect-trust");
  await main.getByRole("button", { name: "Trust and connect" }).click();
  await waitConnected(page);
  await terminal(page).click();
  await page.keyboard.type("echo via-jump-$((6*7))\n");
  await terminalFind(page, "via-jump-42");
  await closeFind(page);
  await snap(page, "jump-terminal");
});

test("the connection form groups the jump host and keepalive settings", async ({
  page,
}) => {
  const manifest = await pluginManifest(page.request, "ssh");
  await page.goto("/");
  await page.getByRole("button", { name: "Add connection" }).click();
  const dialog = page.getByRole("dialog", { name: "Add connection" });
  await dialog.getByText(manifest.title, { exact: true }).first().click();
  await dialog
    .locator('[data-field-path="jump_enabled"]')
    .getByRole("switch")
    .click();
  for (const key of ["jump_host", "jump_host_key", "jump_auth"]) {
    await expect(
      dialog.locator(`[data-field-path="${key}"]`).first(),
    ).toBeVisible();
  }
  await expect(
    dialog.locator('[data-field-path="keepalive_interval"]'),
  ).toBeVisible();
  await dialog
    .locator('[data-field-path="jump_host"]')
    .scrollIntoViewIfNeeded();
  await snapOverlay(page, "connection-form-jump-host");
  await dialog.getByRole("button", { name: "Cancel" }).click();
});

test("a web tunnel opens a page only the SSH server can reach", async ({
  page,
}) => {
  const { name } = await createLiveConnection(page, "ssh");
  await openConnection(page, name);
  await waitConnected(page);
  const main = page.getByRole("main");
  await main.getByRole("tab", { name: "Tunnels" }).click();
  await expect(main.getByText(/No web tunnels/)).toBeVisible();
  await snap(page, "tunnels-empty");

  await main.getByRole("button", { name: "New tunnel" }).click();
  const form = page.getByRole("dialog");
  await form.getByLabel("Name").fill("Loopback app");
  await form.getByLabel("Port").fill(String(tunnelPort));
  await snapOverlay(page, "tunnel-form");
  await form
    .getByRole("button", { name: /^(Save|Create|New tunnel)$/ })
    .click();
  await expect(form).toBeHidden();
  await expect(
    page.locator(".shell-toast", { hasText: 'Tunnel "Loopback app" created' }),
  ).toBeVisible();

  const row = main.locator("tbody tr").filter({ hasText: "Loopback app" });
  await expect(row).toContainText(`localhost:${tunnelPort}`);
  await expect(row.locator('td[data-col="createdAt"]')).toHaveText(
    /^(just now|\d+s)$/,
  );
  await snap(page, "tunnels-list");
  // The inline button's column fits its label at desktop and laptop widths.
  const open = row.getByRole("button", { name: "Open Loopback app" });
  for (const width of [1440, 1024]) {
    await page.setViewportSize({ width, height: 900 });
    await expect(open).toHaveText("Open");
    expect(
      await open.evaluate((b) => {
        const label = b.querySelector<HTMLElement>('[data-pc-section="label"]');
        const cell = b.closest("td")!.getBoundingClientRect();
        const box = b.getBoundingClientRect();
        return (
          (!label || label.scrollWidth <= label.clientWidth) &&
          box.right <= cell.right &&
          box.left >= cell.left
        );
      }),
      `inline action fits at ${width}`,
    ).toBe(true);
  }
  await page.setViewportSize({ width: 1440, height: 900 });

  await row.getByRole("button", { name: "Open Loopback app" }).click();
  const confirm = page.getByRole("dialog");
  await expect(confirm).toContainText("Every request through it is audited");
  await expect(confirm).toContainText(`localhost:${tunnelPort}`);
  await snapOverlay(page, "tunnel-open-confirm");
  const popup = page.waitForEvent("popup");
  await confirm.getByRole("button", { name: "Open", exact: true }).click();
  const opened = await popup;
  await expect(opened.getByRole("heading", { name: tunnelPage })).toBeVisible({
    timeout: 20_000,
  });
  // The tab took its proxy code from the app, then dropped its opener.
  expect(new URL(opened.url()).pathname).not.toContain("proxy-auth");
  expect(await opened.evaluate(() => window.opener)).toBeNull();
  // A popup left behind the app tab paints no frames to capture.
  await opened.bringToFront();
  await opened.screenshot({
    path: `${live.root}/tmp/screens/ssh-depth/tunnel-opened.png`,
    timeout: 15_000,
  });
  await opened.close();

  await row.locator('[data-test="row-menu-button"]').click();
  await page
    .locator('[data-test="grid-row-menu"]')
    .getByRole("menuitem", { name: "Delete" })
    .click();
  await page
    .getByRole("dialog")
    .getByRole("button", { name: /^Delete/ })
    .click();
  await expect(
    page.locator(".shell-toast", { hasText: 'Tunnel "Loopback app" deleted' }),
  ).toBeVisible();
  await expect(main.getByText(/No web tunnels/)).toBeVisible();

  // Nothing listens on port 1 of the SSH server: the tab explains why.
  await main.getByRole("button", { name: "New tunnel" }).click();
  await form.getByLabel("Name").fill("Nothing here");
  await form.getByLabel("Port").fill("1");
  await form
    .getByRole("button", { name: /^(Save|Create|New tunnel)$/ })
    .click();
  await expect(form).toBeHidden();
  const dead = main.locator("tbody tr").filter({ hasText: "Nothing here" });
  await dead.getByRole("button", { name: "Open Nothing here" }).click();
  const deadPopup = page.waitForEvent("popup");
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Open", exact: true })
    .click();
  const failed = await deadPopup;
  await expect(
    failed.getByRole("heading", { name: "Could not reach the service" }),
  ).toBeVisible({ timeout: 20_000 });
  await expect(failed.getByText(/could not open localhost:1/)).toBeVisible();
  await failed.bringToFront();
  await failed.screenshot({
    path: `${live.root}/tmp/screens/ssh-depth/tunnel-unreachable.png`,
    timeout: 15_000,
  });
  await failed.close();
});
