import { AxeBuilder } from "@axe-core/playwright";
import type { Page } from "@playwright/test";
import { a11yViolations } from "../a11y";
import type { LiveProtocol } from "../connections";
import { uniqueName } from "../fixtures";
import { setTheme } from "../snap";
import { expect, main, test } from "../smoke";
import { newFolder, openFolder, uploadText } from "./browser";

// Where each target lets the test user write.
const starts: Partial<Record<LiveProtocol, string | null>> = {
  sftp: "data",
  ftp: null,
  ftps: null,
  smb: null,
  s3: null,
  webdav: null,
};

const fileRows = (page: Page) => main(page).locator('[role="row"][data-row]');

// The file panel only: the workspace chrome around it is checked elsewhere.
// The upload Button is the control; FileUpload's native input behind it only
// receives the chosen files.
const PANEL =
  '[data-pc-name="splitter"]:has([role="grid"][aria-label="Files"])';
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

for (const [protocol, start] of Object.entries(starts)) {
  test(`${protocol}: file rows pass axe in both themes and a click on any cell hands the arrows that row`, async ({
    page,
    connectLive,
  }) => {
    await connectLive(protocol as LiveProtocol);
    if (start) await openFolder(page, start);
    const work = uniqueName("rows");
    await newFolder(page, work);
    await openFolder(page, work);
    await uploadText(page, "a.txt", "first");
    await uploadText(page, "b.txt", "second");
    await expect(fileRows(page)).toHaveCount(2);
    for (const theme of ["light", "dark"] as const) {
      await setTheme(page, theme);
      expect(await rowViolations(page)).toEqual([]);
    }

    const first = fileRows(page).first();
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
    await expect(next).toHaveAttribute("aria-current", "true");
    expect(await scrollTop()).toBe(before);
  });
}
