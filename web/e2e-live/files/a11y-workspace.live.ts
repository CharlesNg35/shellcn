import { expectNoA11yIssues } from "../a11y";
import { expect, main, test } from "../smoke";

// The connection header and the workspace tab bar are shell, shared by every
// plugin: the subtitle keeps AA contrast and each tab controls a rendered panel.
for (const proto of ["s3", "smb"] as const) {
  test(`${proto} workspace header and tabs have no serious axe issues`, async ({
    page,
    connectLive,
  }) => {
    await connectLive(proto);
    const header = main(page).locator("header").first();
    await expect(header.getByRole("heading", { level: 1 })).toBeVisible();

    for (const tab of await main(page).getByRole("tab").all()) {
      const controls = await tab.getAttribute("aria-controls");
      expect(controls, "tab names the panel it controls").toBeTruthy();
      await expect(page.locator(`[id="${controls}"]`)).toHaveAttribute(
        "role",
        "tabpanel",
      );
    }

    await expectNoA11yIssues(page, `${proto} workspace header and tabs`, {
      include: ["main header", 'main [role="tablist"]'],
    });
  });
}
