import { a11yViolations } from "../a11y";
import { snapOverlay } from "../snap";
import { expect, test } from "../smoke";

test("a Select whose options overflow scrolls its listbox, which the keyboard reaches", async ({
  page,
}) => {
  await page.goto("/");
  await page.getByRole("button", { name: "Add connection" }).click();
  const dialog = page.getByRole("dialog", { name: "Add connection" });
  await dialog.getByText("SSH", { exact: true }).first().click();
  // Force the option list to overflow whatever the option count, so the
  // scroll container is real.
  await page.addStyleTag({
    content:
      '[data-pc-section="listcontainer"] { max-height: 40px !important; }',
  });
  await dialog.getByRole("combobox", { name: "Environment" }).click();
  const listbox = page.getByRole("listbox");
  await expect(listbox).toBeVisible();
  expect(
    await listbox.evaluate((el) => el.scrollHeight > el.clientHeight),
    "the listbox itself scrolls",
  ).toBe(true);
  const issues = await a11yViolations(page, {
    include: '[data-pc-section="overlay"]',
  });
  expect(issues.filter((v) => v.id === "scrollable-region-focusable")).toEqual(
    [],
  );
  await page.keyboard.press("ArrowDown");
  await page.keyboard.press("ArrowDown");
  await page.keyboard.press("ArrowDown");
  await expect(
    listbox.getByRole("option").nth(2),
    "keyboard focus scrolls the option into the listbox",
  ).toBeInViewport();
  await snapOverlay(page, "select-listbox-scroll");
});
