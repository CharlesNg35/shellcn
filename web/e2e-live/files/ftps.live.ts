import { a11yViolations } from "../a11y";
import { expect, expectSeededFiles, test } from "../smoke";

test("ftps smoke: lists the seeded tree and opens a 20k-entry folder", async ({
  page,
  connectLive,
}) => {
  await connectLive("ftps");
  await expectSeededFiles(page);
});

test("ftps form: every control is labelled and uses allowed ARIA", async ({
  page,
}) => {
  await page.goto("/");
  await page.getByRole("button", { name: "Add connection" }).click();
  const dialog = page.getByRole("dialog", { name: "Add connection" });
  await dialog.getByText("ftps", { exact: true }).first().click();
  await expect(dialog.getByRole("switch", { name: /verify/i })).toBeVisible();

  const violations = await a11yViolations(page, {
    include: '[role="dialog"]',
  });
  expect(violations).toEqual([]);
});
