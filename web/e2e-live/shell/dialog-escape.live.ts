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
