import { a11yViolations } from "../a11y";
import { live } from "../env";
import { openConnection, pageApi as api, uniqueName } from "../fixtures";
import { snap, snapCurrent } from "../snap";
import { expect, main, test } from "../smoke";

test.use({ video: "on" });

test("the keyboard reaches everything without stealing terminal keys", async ({
  page,
  connectLive,
}) => {
  const conn = await connectLive("ssh");
  const term = page.locator(".xterm").first();
  await expect(term).toBeVisible({ timeout: 30_000 });
  await term.click();
  await page.keyboard.press("Alt+w");
  await expect(term).toBeVisible();
  await page.keyboard.type("?");
  await expect(page.locator('[data-test="shortcuts-dialog"]')).toBeHidden();

  await page.locator("body").click({ position: { x: 5, y: 5 } });
  await page.goto("/");
  await expect(page.locator('[data-test="connection-count"]')).toBeVisible();
  await page.keyboard.press("Shift+?");
  const sheet = page.locator('[data-test="shortcuts-dialog"]');
  await expect(sheet).toBeVisible();
  await snapCurrent(page, "shortcuts");
  await page.keyboard.press("Escape");
  await expect(sheet).toBeHidden();

  await page.keyboard.press("Control+k");
  const palette = page.locator('[data-test="command-palette"]');
  await expect(palette).toBeVisible();
  await snapCurrent(page, "palette-empty");
  await page.keyboard.type(conn.name);
  await snapCurrent(page, "palette-query");
  await page.keyboard.press("Enter");
  await expect(palette).toBeHidden();
  await expect(main(page)).toContainText(conn.name);

  // Focus is in the terminal now, which keeps Ctrl+K; Ctrl+Shift+P still works.
  await page.keyboard.press("Control+Shift+P");
  await expect(palette).toBeVisible();
  await expect(palette.getByRole("combobox")).toBeFocused();
  await page.keyboard.type("open settings");
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(/\/settings/);
});

for (const width of [1920, 1280, 1024, 390]) {
  test(`the shell fits a ${width}px window`, async ({ page }) => {
    const height = width === 390 ? 844 : 900;
    await page.setViewportSize({ width, height });
    await page.goto("/");
    await expect(page.getByRole("main")).toBeVisible();
    const overflow = await page.evaluate(
      () => document.documentElement.scrollWidth - window.innerWidth,
    );
    expect(overflow).toBeLessThanOrEqual(0);
    await snap(page, `home-${width}`);

    if (width === 390) {
      await page.getByRole("button", { name: "Open navigation" }).click();
      await expect(
        page.getByRole("navigation", { name: "Connections" }),
      ).toBeVisible();
      await snapCurrent(page, `drawer-${width}`);
      await page.keyboard.press("Escape");
    } else if (width < 1280) {
      await expect(
        page.getByRole("button", { name: "Expand sidebar" }),
      ).toBeVisible();
    }

    await page.goto("/settings");
    await snap(page, `settings-${width}`);
  });
}

test("the sidebar stays open below 1280px once pinned, across reloads", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1100, height: 800 });
  await page.goto("/");
  await page.getByRole("button", { name: "Expand sidebar" }).click();
  await page.getByRole("button", { name: "Pin sidebar open" }).click();
  await page.reload();
  const sidebar = page.locator('[data-test="app-sidebar"]');
  await expect(
    page.getByRole("button", { name: "Unpin sidebar" }),
  ).toBeVisible();
  await expect(sidebar.getByRole("link", { name: "ShellCN" })).toBeVisible();
  await expect(sidebar.getByText("ShellCN", { exact: true })).toBeHidden();
  expect((await sidebar.boundingBox())?.width ?? 0).toBeGreaterThan(200);
  await snap(page, "sidebar-pinned-1100");
  await page.getByRole("button", { name: "Unpin sidebar" }).click();
  await expect(
    page.getByRole("button", { name: "Expand sidebar" }),
  ).toBeVisible();
});

test("a changed SSH host key is a server identity warning with a deliberate trust path", async ({
  page,
}) => {
  test.setTimeout(120_000);
  const ssh = live.targets.ssh;
  const name = uniqueName("live-keychanged");
  await page.goto("/");
  const pinned = `SHA256:${"A".repeat(43)}`;
  await api(page, "POST", "/connections", {
    name,
    protocol: "ssh",
    transport: "direct",
    config: {
      host: ssh.host,
      port: ssh.port,
      user: ssh.user,
      password: ssh.password,
      host_key: pinned,
    },
    preserveCredentials: [],
    recording: {},
    environment: "dev",
  });
  await openConnection(page, name);
  const card = main(page);
  await expect(card.getByText("Server identity changed")).toBeVisible({
    timeout: 30_000,
  });
  await expect(card.getByText("This may be an attack")).toBeVisible();
  await expect(card.getByTestId("trust-expected")).toContainText(pinned);
  await expect(card.getByTestId("trust-fingerprint")).toContainText(
    /SHA256:[A-Za-z0-9+/]{43}/,
  );
  await expect(card.getByText("Authentication failed")).toHaveCount(0);
  await snapCurrent(page, "host-key-changed");
  await card
    .getByRole("button", { name: "Trust the new host key and connect" })
    .click();
  await expect(card.getByRole("button", { name: "Disconnect" })).toBeVisible({
    timeout: 30_000,
  });
});

test("the shortcut sheet scrolls from the keyboard and passes axe", async ({
  page,
}) => {
  // Short enough that the sheet always overflows, so the scroll steps run.
  await page.setViewportSize({ width: 1280, height: 600 });
  await page.goto("/");
  await expect(page.locator('[data-test="connection-count"]')).toBeVisible();
  await page.keyboard.press("Shift+?");
  const region = page.getByRole("region", { name: "Shortcut list" });
  await expect(region).toBeVisible();
  expect(await region.evaluate((el) => el.scrollHeight > el.clientHeight)).toBe(
    true,
  );
  await region.focus();
  await page.keyboard.press("End");
  await expect
    .poll(() => region.evaluate((el) => el.scrollTop))
    .toBeGreaterThan(0);
  await expect(region.locator("dt").last()).toBeInViewport();
  await page.keyboard.press("Home");
  await expect.poll(() => region.evaluate((el) => el.scrollTop)).toBe(0);
  await expect(region.getByText("Open a column header's menu")).toBeVisible();
  for (const dark of [false, true]) {
    await page.evaluate(
      (d) => document.documentElement.classList.toggle("dark", d),
      dark,
    );
    expect(
      await a11yViolations(page, { include: '[role="dialog"]' }),
      `shortcut sheet (${dark ? "dark" : "light"})`,
    ).toEqual([]);
  }
  await snapCurrent(page, "shortcut-sheet-scrolled");
});
