import { AxeBuilder } from "@axe-core/playwright";
import type { Page } from "@playwright/test";
import { a11yViolations } from "../a11y";
import { snapOverlay } from "../snap";
import { expect, expectRow, grid, main, openTreeItem, test } from "../smoke";

const OVERLAY = '[data-pc-section="overlay"]';

// label-content-name-mismatch is experimental in axe, so it is asked for by
// name on top of the WCAG rule set, in both themes.
async function overlayViolations(page: Page): Promise<string[]> {
  const found: string[] = [];
  for (const dark of [false, true]) {
    await page.evaluate(
      (d) => document.documentElement.classList.toggle("dark", d),
      dark,
    );
    const theme = dark ? "dark" : "light";
    const wcag = await a11yViolations(page, { include: OVERLAY });
    const naming = await new AxeBuilder({ page })
      .include(OVERLAY)
      .withRules(["label-content-name-mismatch"])
      .analyze();
    found.push(
      ...wcag.map((v) => `${theme} ${v.id}: ${v.targets.join(", ")}`),
      ...naming.violations.map((v) => `${theme} ${v.id}`),
    );
  }
  await page.evaluate(() => document.documentElement.classList.remove("dark"));
  return found;
}

test("a MultiSelect's options are named by their text and its checkboxes only draw the choice", async ({
  page,
  connectLive,
}) => {
  await connectLive("docker");
  await openTreeItem(page, "Containers");
  await expectRow(page, "live-idle");
  const headers = grid(page).getByRole("columnheader");
  const before = await headers.count();

  await main(page).locator('[data-test="column-chooser"]').click();
  const listbox = page.getByRole("listbox");
  await expect(listbox).toBeVisible();
  expect(await overlayViolations(page)).toEqual([]);
  await snapOverlay(page, "overlay-option-names-multiselect");

  const image = listbox.getByRole("option", { name: "Image", exact: true });
  await expect(image).toHaveAttribute("aria-selected", "true");
  // The checkbox is inert, so a click where it is drawn lands on the option.
  const box = await image
    .locator('[data-pc-name="pcoptioncheckbox"]')
    .boundingBox();
  await page.mouse.click(box!.x + box!.width / 2, box!.y + box!.height / 2);
  await expect(image).toHaveAttribute("aria-selected", "false");
  await expect(headers).toHaveCount(before - 1);

  await page.keyboard.press("Space");
  await expect(
    listbox.locator('[role="option"][data-p-focused="true"]'),
  ).toHaveAttribute("aria-selected", "true");
  await expect(headers).toHaveCount(before);
});

test("an AutoComplete's options are named by everything they show", async ({
  page,
  connectLive,
}) => {
  await connectLive("docker");
  await openTreeItem(page, "Networks");
  await expectRow(page, "live-net");
  await main(page)
    .getByRole("row")
    .filter({ hasText: "live-net" })
    .first()
    .click();
  await main(page)
    .getByRole("tab", { name: /Topology/ })
    .click();
  const find = main(page).getByRole("combobox", { name: "Find node" });
  await find.fill("live");
  const option = page
    .getByRole("listbox")
    .getByRole("option", { name: /^live-logger/ })
    .first();
  await expect(option).toBeVisible({ timeout: 60_000 });
  await expect(option).toHaveAccessibleName(/^live-logger\s+Container$/);
  expect(await overlayViolations(page)).toEqual([]);
  await snapOverlay(page, "overlay-option-names-autocomplete");
});
