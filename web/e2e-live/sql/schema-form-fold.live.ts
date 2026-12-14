import { snapCurrent } from "../snap";
import { expect, test } from "../smoke";

test("folding a settings group hides its fields at once, so Tab skips them", async ({
  page,
  connectLive,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await connectLive("postgresql");
  await page
    .getByRole("button", { name: "Edit connection", exact: true })
    .first()
    .click();
  const dialog = page.getByRole("dialog", { name: /Edit connection/i });
  const toggle = dialog.getByRole("button", { name: "Advanced" });
  await expect(toggle).toHaveAttribute("aria-expanded", "false");
  const fields = dialog.getByLabel(/^(Query timeout|Row limit|Pool size)/);

  for (const fold of ["Enter", "click"] as const) {
    await toggle.click();
    await expect(toggle).toHaveAttribute("aria-expanded", "true");
    await expect(fields.first()).toBeVisible();

    if (fold === "Enter") {
      await toggle.focus();
      await page.keyboard.press("Enter");
    } else {
      await toggle.click();
    }
    await page.keyboard.press("Tab");
    const inside = await page.evaluate(
      () =>
        !!document.activeElement?.closest('[data-pc-name="fieldset"]') &&
        document.activeElement?.getAttribute("aria-label") !== "Advanced",
    );
    expect(inside, `focus after ${fold}`).toBe(false);
    expect(await page.evaluate(() => document.activeElement?.tagName)).not.toBe(
      "BODY",
    );
    for (const field of await fields.all()) await expect(field).toBeHidden();
  }
  // The theme flips by class so the dialog and its focus stay put.
  for (const dark of [false, true]) {
    await page.evaluate(
      (d) => document.documentElement.classList.toggle("dark", d),
      dark,
    );
    await snapCurrent(page, "schema-form-folded");
  }
  await page.evaluate(() => document.documentElement.classList.remove("dark"));
});
