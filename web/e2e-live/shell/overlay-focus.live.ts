import { expect, test } from "../smoke";

test("Escape on a select in a dialog closes its list first, then the dialog, and the dialog even while the select is closed", async ({
  page,
}) => {
  await page.goto("/settings/users");
  await page.getByRole("tab", { name: /Invitations/ }).click();
  const invite = page.getByRole("button", { name: /Invite user/ });
  await invite.click();
  const dialog = page.getByRole("dialog", { name: "Invite a user" });
  await expect(dialog).toBeVisible();
  const role = dialog.getByRole("combobox", { name: /Role/ });
  await expect(dialog.getByRole("textbox", { name: /Email/ })).toBeFocused();

  await role.focus();
  await page.keyboard.press("Enter");
  await expect(role).toHaveAttribute("aria-expanded", "true");
  await page.keyboard.press("Escape");
  await expect(role).toHaveAttribute("aria-expanded", "false");
  await expect(dialog).toBeVisible();

  await expect(role).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await expect(invite).toBeFocused();
});

test("closing a drawer hands focus back to the control that opened it", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto("/");
  const bell = page.getByRole("button", { name: /^Notifications/ }).first();
  await bell.click();
  const drawer = page.getByRole("dialog");
  await expect(drawer).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(drawer).toBeHidden();
  await expect(bell).toBeFocused();

  await page.setViewportSize({ width: 700, height: 900 });
  const menu = page.getByRole("button", { name: "Open navigation" });
  await menu.click();
  const nav = page.getByRole("dialog", { name: "Navigation" });
  await expect(nav).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(nav).toBeHidden();
  await expect(menu).toBeFocused();
});

test("a popover opened from a button takes focus, and Escape hands it back", async ({
  page,
}) => {
  await page.goto("/settings/activity");
  const more = page.getByRole("button", { name: /^More/ });
  await more.click();
  const popover = page.getByRole("dialog", { name: "More audit filters" });
  await expect(popover).toBeVisible();
  await expect
    .poll(() => popover.evaluate((el) => el.contains(document.activeElement)))
    .toBe(true);
  await page.keyboard.press("Escape");
  await expect(popover).toBeHidden();
  await expect(more).toBeFocused();

  await more.click();
  await expect(popover).toBeVisible();
  const date = popover.getByRole("combobox", { name: "Date range" });
  await date.focus();
  await expect(date).toHaveAttribute("aria-expanded", "true");
  await page.keyboard.press("Escape");
  await expect(date).toHaveAttribute("aria-expanded", "false");
  await expect(popover).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(popover).toBeHidden();
  await expect(more).toBeFocused();
});
