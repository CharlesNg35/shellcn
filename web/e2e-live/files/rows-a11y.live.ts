import { AxeBuilder } from "@axe-core/playwright";
import type { Page } from "@playwright/test";
import { a11yViolations } from "../a11y";
import type { LiveProtocol } from "../connections";
import { setTheme } from "../snap";
import { expect, main, test } from "../smoke";

const protocols: LiveProtocol[] = [
  "sftp",
  "ftp",
  "ftps",
  "smb",
  "s3",
  "webdav",
];

const fileRows = (page: Page) => main(page).locator('[role="row"][data-row]');

// The file panel only: the workspace chrome around it is checked elsewhere.
// The upload Button is the control; FileUpload's native input behind it only
// receives the chosen files.
const PANEL = '[role="tabpanel"]';
const UPLOAD_INPUT = 'input[type="file"]';

// label-content-name-mismatch is experimental in axe, so it is asked for by
// name on top of the WCAG rule set.
async function rowViolations(page: Page): Promise<string[]> {
  const wcag = await a11yViolations(page, {
    include: PANEL,
    exclude: UPLOAD_INPUT,
  });
  const naming = await new AxeBuilder({ page })
    .include(PANEL)
    .withRules(["label-content-name-mismatch"])
    .analyze();
  return [
    ...wcag.map((v) => `${v.id}: ${v.targets.join(", ")}`),
    ...naming.violations.map(
      (v) => `${v.id}: ${v.nodes.map((n) => n.target.join(" ")).join(", ")}`,
    ),
  ];
}

for (const protocol of protocols) {
  test(`${protocol}: file rows pass axe in both themes and a click on any cell hands the arrows that row`, async ({
    page,
    connectLive,
  }) => {
    await connectLive(protocol);
    await expect(fileRows(page).first()).toBeVisible({ timeout: 20_000 });
    for (const theme of ["light", "dark"] as const) {
      await setTheme(page, theme);
      expect(await rowViolations(page)).toEqual([]);
    }

    // A file (it has a size) with another row after it.
    const first = fileRows(page)
      .filter({ hasText: /\d (B|KiB|MiB|GiB)\s*$/ })
      .first();
    const firstName = await first.getAttribute("aria-label");
    const index = Number(await first.getAttribute("data-row"));
    const scrollTop = () =>
      first.evaluate((el) => {
        let node = el.parentElement;
        while (node && node.scrollHeight <= node.clientHeight)
          node = node.parentElement;
        return node?.scrollTop ?? 0;
      });
    const before = await scrollTop();
    // The size cell is the last one in the row.
    await first.getByRole("gridcell").last().click();
    await expect(first).toBeFocused();
    await page.keyboard.press("ArrowDown");
    const next = fileRows(page).nth(index + 1);
    await expect(next).toBeFocused();
    expect(await next.getAttribute("aria-label")).not.toBe(firstName);
    // The selection follows onto a file; a folder only takes focus.
    if (/\d (B|KiB|MiB|GiB)\s*$/.test((await next.textContent()) ?? ""))
      await expect(next).toHaveAttribute("aria-current", "true");
    expect(await scrollTop()).toBe(before);
  });
}
