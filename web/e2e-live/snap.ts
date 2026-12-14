import { resolve } from "node:path";
import { expect, test, type Locator, type Page } from "@playwright/test";
import { live } from "./env";

type Theme = "light" | "dark";

type ScreenshotOptions = NonNullable<Parameters<Page["screenshot"]>[0]>;

// Review screenshots are evidence, not assertions: a capture that times out on
// a loaded host (a popup still waiting for fonts, a full page mid-resize) is
// noted on the test and in the log, and the test goes on.
export async function screenshotQuietly(
  target: Page | Locator,
  options: ScreenshotOptions,
): Promise<boolean> {
  try {
    await target.screenshot(options);
    return true;
  } catch (err) {
    const reason =
      err instanceof Error ? err.message.split("\n")[0] : String(err);
    const description = `${options.path ?? "screenshot"}: ${reason}`;
    test.info().annotations.push({ type: "screenshot skipped", description });
    console.warn(`screenshot skipped: ${description}`);
    return false;
  }
}

function slug(text: string): string {
  return text
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-|-$/g, "");
}

async function currentTheme(page: Page): Promise<Theme> {
  const dark = await page.evaluate(() =>
    document.documentElement.classList.contains("dark"),
  );
  return dark ? "dark" : "light";
}

// Picks a theme from the header theme menu, as a user would.
export async function pickTheme(page: Page, theme: Theme): Promise<void> {
  const toggle = page.locator('[data-test="theme-toggle"]:visible').first();
  // On phones the toggle lives in the navigation drawer.
  const drawer = !(await toggle.count());
  if (drawer)
    await page.getByRole("button", { name: "Open navigation" }).click();
  await toggle.click();
  await page
    .getByRole("menuitem", { name: new RegExp(`^${theme}`, "i") })
    .click();
  if (!drawer) return;
  // Escape closes the innermost overlay; while the menu is still closing it
  // takes the key, so press again until the drawer itself has closed.
  const opener = page.getByRole("button", { name: "Open navigation" });
  await expect(async () => {
    if ((await opener.getAttribute("aria-expanded")) === "true")
      await page.keyboard.press("Escape");
    await expect(opener).toHaveAttribute("aria-expanded", "false", {
      timeout: 500,
    });
  }).toPass();
}

// Flips the theme through the real toggle, as a user would.
export async function setTheme(page: Page, theme: Theme): Promise<void> {
  if ((await currentTheme(page)) === theme) return;
  await pickTheme(page, theme);
  await expect(page.locator("html")).toHaveClass(
    theme === "dark" ? /\bdark\b/ : /^(?!.*\bdark\b)/,
  );
  await settle(page);
}

// Moves the pointer off any hover target and waits for finite transitions
// (spinners and pulses loop forever, so they are ignored).
async function settle(page: Page): Promise<void> {
  await page.mouse.move(0, 0);
  await page.waitForFunction(() =>
    document
      .getAnimations()
      .every((a) => a.effect?.getComputedTiming().endTime === Infinity),
  );
}

// Saves full-page screenshots of the current state in both themes to
// tmp/screens/<workstream>/<test>/<name>.<theme>.png, then restores the theme.
export async function snap(page: Page, name: string): Promise<void> {
  const original = await currentTheme(page);
  await settle(page);
  for (const theme of ["light", "dark"] as const) {
    await setTheme(page, theme);
    await shoot(page, name, theme);
  }
  await setTheme(page, original);
}

// Runs snap at each viewport width (as <name>-<width>), then restores the
// original viewport, to review a layout on a wide and a narrow screen.
export async function snapAtWidths(
  page: Page,
  name: string,
  widths: readonly number[] = [1440, 1024],
): Promise<void> {
  const original = page.viewportSize();
  for (const width of widths) {
    await page.setViewportSize({ width, height: 900 });
    await snap(page, `${name}-${width}`);
  }
  if (original) await page.setViewportSize(original);
}

// Saves the current state in the current theme only, for states such as an
// open modal that cover the theme toggle.
export async function snapCurrent(page: Page, name: string): Promise<void> {
  await settle(page);
  await shoot(page, name, await currentTheme(page));
}

// Saves both themes of a state an overlay mask covers (a drawer or modal):
// the theme class is flipped directly because the toggle can't be clicked.
export async function snapOverlay(page: Page, name: string): Promise<void> {
  await settle(page);
  for (let i = 0; i < 2; i++) {
    await shoot(page, name, await currentTheme(page));
    await page.evaluate(() =>
      document.documentElement.classList.toggle("dark"),
    );
  }
}

async function shoot(page: Page, name: string, theme: Theme): Promise<void> {
  const dir = resolve(
    live.root,
    "tmp/screens",
    slug(process.env.LIVE_WORKSTREAM ?? "default"),
    slug(test.info().titlePath.slice(1).join(" ")),
  );
  await screenshotQuietly(page, {
    path: resolve(dir, `${slug(name)}.${theme}.png`),
    fullPage: true,
    animations: "disabled",
  });
}
