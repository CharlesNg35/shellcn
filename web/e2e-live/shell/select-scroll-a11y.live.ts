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

test("a virtual-scrolled Select scrolls a region axe accepts, and Escape returns to its combobox", async ({
  page,
}) => {
  await page.goto("/settings");
  const zone = page.getByRole("combobox", { name: "Time zone" });
  await zone.click();
  const listbox = page.getByRole("listbox");
  await expect(listbox).toBeVisible();
  const scroller = page.locator(
    '[data-pc-section="overlay"] [data-pc-name="virtualscroller"]',
  );
  expect(
    await scroller.evaluate((el) => el.scrollHeight > el.clientHeight),
    "the virtual scroller is the scrolling region",
  ).toBe(true);
  for (const theme of ["light", "dark"] as const) {
    await page.evaluate(
      (dark) => document.documentElement.classList.toggle("dark", dark),
      theme === "dark",
    );
    const issues = await a11yViolations(page, {
      include: '[data-pc-section="overlay"]',
    });
    expect(
      issues.filter((v) => v.id === "scrollable-region-focusable"),
      theme,
    ).toEqual([]);
  }
  await scroller.hover();
  await page.mouse.wheel(0, 2000);
  await expect
    .poll(() => scroller.evaluate((el) => el.scrollTop))
    .toBeGreaterThan(0);
  await snapOverlay(page, "select-virtual-scroll");
  await page.keyboard.press("Escape");
  await expect(listbox).toBeHidden();
  await expect(zone).toBeFocused();
});
