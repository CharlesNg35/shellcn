import { createLiveConnection } from "../connections";
import { openConnection } from "../fixtures";
import { expect, expectPaintedCanvas, main, test } from "../smoke";
import {
  canvasHash,
  clickRemote,
  expectTargetExists,
  expectTargetFile,
  onTarget,
  restartTarget,
  shot,
  toolbar,
  typeThroughToolbar,
  viewport,
} from "./desktop";

test.use({ video: "on" });

test("rdp: a new server certificate is shown for trust and then pinned", async ({
  page,
}) => {
  const expected = onTarget(
    "rdp",
    "openssl x509 -in /etc/xrdp/cert.pem -noout -fingerprint -sha256 | cut -d= -f2",
  );
  const conn = await createLiveConnection(page, "rdpPinned");
  await openConnection(page, conn.name);
  const fingerprint = main(page).getByTestId("trust-fingerprint");
  await expect(fingerprint).toBeVisible({ timeout: 30_000 });
  await expect(fingerprint).toContainText(expected.trim());
  await shot(page, "rdp-trust-challenge");

  await main(page).getByRole("button", { name: "Trust and connect" }).click();
  await expectPaintedCanvas(page);
  await shot(page, "rdp-trusted-connected");

  await main(page).getByRole("button", { name: "Disconnect" }).click();
  await main(page)
    .getByRole("button", { name: "Connect", exact: true })
    .click();
  await expectPaintedCanvas(page);
  await expect(fingerprint).toHaveCount(0);
});

test("rdp: a wrong password fails the connection with a clear error", async ({
  page,
  issues,
}) => {
  issues.allow(/Failed to load resource/);
  const conn = await createLiveConnection(page, "rdpNlaWrongPassword");
  await openConnection(page, conn.name);
  await expect(main(page).getByRole("alert").first()).toContainText(
    /credential|password|authenticat|unauthori/i,
    { timeout: 30_000 },
  );
  await expect(main(page).locator("canvas")).toHaveCount(0);
  await shot(page, "rdp-wrong-password");
});

test("rdp: extended keys, unicode text, shortcuts and the wheel reach the remote", async ({
  page,
}) => {
  test.setTimeout(180_000);
  await restartTarget("rdp-nla", 3389);
  onTarget("rdp-nla", "rm -f /tmp/live-*");
  const conn = await createLiveConnection(page, "rdpNla");
  await openConnection(page, conn.name);
  await expectPaintedCanvas(page);
  await shot(page, "rdp-nla-connected");

  await clickRemote(page, 300, 200);
  await viewport(page).focus();
  await page.keyboard.type("ouch /tmp/live-home");
  await page.keyboard.press("Home");
  await page.keyboard.type("t");
  await page.keyboard.press("End");
  await page.keyboard.type("-end");
  await page.keyboard.press("Enter");
  await expectTargetExists("rdp-nla", "/tmp/live-home-end");

  await page.keyboard.type("Xtouch /tmp/live-del");
  await page.keyboard.press("Home");
  await page.keyboard.press("Delete");
  await page.keyboard.press("Enter");
  await expectTargetExists("rdp-nla", "/tmp/live-del");

  await page.keyboard.type("touch /tmp/live-ctrl-junk");
  await page.keyboard.press("Control+U");
  await page.keyboard.type("touch /tmp/live-ctrl\n");
  await expectTargetExists("rdp-nla", "/tmp/live-ctrl");
  expect(
    onTarget(
      "rdp-nla",
      "test -e /tmp/live-ctrl-junk && echo present || echo absent",
    ),
  ).toBe("absent");

  await page.keyboard.type("clear; seq 400\n");
  await page.waitForTimeout(1000);
  const before = await canvasHash(page);
  const box = await viewport(page).boundingBox();
  await page.mouse.move(box!.x + box!.width * 0.25, box!.y + box!.height * 0.3);
  await page.mouse.wheel(0, -1200);
  await expect
    .poll(() => canvasHash(page), { message: "wheel scrolls the remote xterm" })
    .not.toBe(before);
  await shot(page, "rdp-nla-scrolled");

  await toolbar(page)
    .getByRole("button", { name: "Send special keys" })
    .click();
  await page.getByRole("menuitem", { name: "Ctrl+Alt+Del" }).click();
  await expectPaintedCanvas(page);
});

test("rdp: pasted text is typed as unicode characters, shifted symbols included", async ({
  page,
}) => {
  onTarget("rdp", "rm -f /tmp/live-uni");
  const conn = await createLiveConnection(page, "rdp");
  await openConnection(page, conn.name);
  await expectPaintedCanvas(page);
  await clickRemote(page, 300, 200);
  await typeThroughToolbar(page, "echo 'Typed-OK: ~|{}?' > /tmp/live-uni\n");
  await expectTargetFile("rdp", "/tmp/live-uni", "Typed-OK: ~\\|\\{\\}\\?");
  await shot(page, "rdp-unicode-typed");
});
