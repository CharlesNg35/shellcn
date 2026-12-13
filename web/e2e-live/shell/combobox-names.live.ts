import type { Locator, Page } from "@playwright/test";
import { expect, test } from "../smoke";

async function unnamedPickers(scope: Locator): Promise<string[]> {
  const bad: string[] = [];
  for (const combo of await scope.getByRole("combobox").all()) {
    if (!(await combo.isVisible())) continue;
    const name =
      /combobox "([^"]*)"/.exec(await combo.ariaSnapshot())?.[1]?.trim() ?? "";
    const value = ((await combo.textContent()) ?? "")
      .replace(/\s+/g, " ")
      .trim();
    if (name === "" || name === value) bad.push(name || "(unnamed)");
  }
  return bad;
}

async function checkDialog(
  page: Page,
  open: () => Promise<void>,
  title: string | RegExp,
): Promise<void> {
  await open();
  const dialog = page.getByRole("dialog", { name: title });
  await expect(dialog).toBeVisible();
  await expect(dialog.getByRole("combobox").first()).toBeVisible();
  expect(await unnamedPickers(dialog), String(title)).toEqual([]);
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
}

test("every picker in the main dialogs is named by its label, not its value", async ({
  page,
}) => {
  await page.goto("/");
  await checkDialog(
    page,
    async () => {
      await page.getByRole("button", { name: "Add connection" }).click();
      await page
        .getByRole("dialog", { name: "Add connection" })
        .getByText("SSH", { exact: true })
        .first()
        .click();
    },
    "Add connection",
  );

  await page.goto("/settings/users");
  await checkDialog(
    page,
    () => page.getByRole("button", { name: /New user/ }).click(),
    /user/i,
  );
  await page.getByRole("tab", { name: /Invitations/ }).click();
  await checkDialog(
    page,
    () => page.getByRole("button", { name: /Invite user/ }).click(),
    "Invite a user",
  );

  await page.goto("/credentials");
  await checkDialog(
    page,
    () =>
      page
        .getByRole("button", { name: /New credential/ })
        .first()
        .click(),
    /credential/i,
  );

  await page.goto("/settings/ai");
  await checkDialog(
    page,
    () =>
      page
        .getByRole("button", { name: /Add provider/ })
        .first()
        .click(),
    /provider/i,
  );

  await page.goto("/settings");
  const main = page.getByRole("main");
  await expect(main.getByRole("combobox").first()).toBeVisible();
  expect(await unnamedPickers(main)).toEqual([]);
});
