import type { Page } from "@playwright/test";
import { seedLogTargets } from "./logTargets";
import { expect, test } from "../smoke";
import { logViewport, openContainerTab } from "../observability";

// Counts animation frames in which the log viewport holds lines but none of
// them with text is inside its visible box (a blank viewport flash).
async function watchBlankFrames(page: Page): Promise<void> {
  await page.evaluate(() => {
    const w = window as unknown as { blankFrames: number; framesSeen: number };
    w.blankFrames = 0;
    w.framesSeen = 0;
    const tick = () => {
      const view = [
        ...document.querySelectorAll<HTMLElement>('[data-test="log-viewport"]'),
      ].find((el) => el.offsetParent !== null);
      if (view && view.scrollHeight > view.clientHeight + 36) {
        w.framesSeen += 1;
        const box = view.getBoundingClientRect();
        const visible = [
          ...view.querySelectorAll<HTMLElement>('[data-test="log-line"]'),
        ].some((line) => {
          const r = line.getBoundingClientRect();
          return (
            r.bottom > box.top + 4 &&
            r.top < box.bottom - 4 &&
            (line.textContent ?? "").trim().length > 0
          );
        });
        if (!visible) w.blankFrames += 1;
      }
      requestAnimationFrame(tick);
    };
    requestAnimationFrame(tick);
  });
}

test.describe("log first frame", () => {
  test.beforeAll(() => {
    test.setTimeout(180_000);
    seedLogTargets();
  });

  for (const wrap of [false, true]) {
    test(`the log viewport never shows a blank frame while the first lines load (wrap ${wrap ? "on" : "off"})`, async ({
      page,
      connectLive,
    }) => {
      await connectLive("docker");
      await page.evaluate(
        (on) => localStorage.setItem("shellcn.logs.wrap", String(on)),
        wrap,
      );
      await watchBlankFrames(page);
      await openContainerTab(page, "live-spam", "Logs");
      await expect(
        logViewport(page).locator('[data-test="log-line"]').first(),
      ).toBeVisible({ timeout: 20_000 });
      await page.waitForTimeout(3000);
      const { blankFrames, framesSeen } = await page.evaluate(() => {
        const w = window as unknown as {
          blankFrames: number;
          framesSeen: number;
        };
        return { blankFrames: w.blankFrames, framesSeen: w.framesSeen };
      });
      console.log(`wrap=${wrap} frames=${framesSeen} blank=${blankFrames}`);
      expect(framesSeen).toBeGreaterThan(30);
      expect(blankFrames).toBe(0);
    });
  }
});
