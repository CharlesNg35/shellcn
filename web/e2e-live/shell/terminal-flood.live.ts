import type { Page } from "@playwright/test";
import { createLiveConnection } from "../connections";
import { expect, openConnection, test } from "../fixtures";
import { snap } from "../snap";
import {
  allConnected,
  focusPane,
  panes,
  reset,
} from "../terminal-grid-helpers";
import {
  inputLatency,
  installGridProbe,
  median,
  startFrames,
} from "../terminal-grid-probe";

// The trace recorder snapshots the DOM on the main thread and would show up in
// the frame timings.
test.use({ trace: "off" });

const PROMPT = "FLOODPROMPT";
// Measured at 118-140 ms on a loaded dev host: everything the server let
// through before the interrupt is the SSH channel's 2 MB window plus the
// terminal's credit, and xterm parses that within a few frames.
const CTRL_C_TO_PROMPT_MS = 750;
const MIN_FPS = 45;

let name = "";

test.beforeAll(async ({ browser }) => {
  const page = await browser.newPage();
  ({ name } = await createLiveConnection(page, "ssh"));
  await page.close();
});

test.beforeEach(async ({ page }) => {
  await installGridProbe(page);
  await openConnection(page, name);
  await reset(page);
  await allConnected(page, 1);
});

async function typeLine(page: Page, line: string): Promise<void> {
  await focusPane(page, 0);
  await page.keyboard.type(line);
  await page.keyboard.press("Enter");
}

const flood = (tag: string) => `yes "${tag}$(printf '%064d' 0)"`;

// Starts timing at the Ctrl+C keydown and stops on the first frame whose
// visible rows show the prompt again.
async function armPromptTimer(page: Page): Promise<void> {
  await page.evaluate((prompt) => {
    const timer = { pressed: 0, shown: 0 };
    (window as unknown as { __promptTimer: typeof timer }).__promptTimer =
      timer;
    window.addEventListener(
      "keydown",
      (e) => {
        if (e.ctrlKey && e.key.toLowerCase() === "c" && !timer.pressed)
          timer.pressed = e.timeStamp;
      },
      { capture: true },
    );
    const rows = () =>
      [...document.querySelectorAll("[data-terminal-grid-pane] .xterm-rows")]
        .map((r) => r.textContent ?? "")
        .join("\n");
    const tick = (now: number) => {
      if (timer.pressed && rows().includes(prompt)) {
        timer.shown = now;
        return;
      }
      requestAnimationFrame(tick);
    };
    requestAnimationFrame(tick);
  }, PROMPT);
}

async function promptDelay(page: Page): Promise<number> {
  await expect
    .poll(
      () =>
        page.evaluate(
          () =>
            (window as unknown as { __promptTimer: { shown: number } })
              .__promptTimer.shown,
        ),
      { timeout: 30_000 },
    )
    .toBeGreaterThan(0);
  return page.evaluate(() => {
    const t = (
      window as unknown as { __promptTimer: { pressed: number; shown: number } }
    ).__promptTimer;
    return Math.round(t.shown - t.pressed);
  });
}

test("Ctrl+C stops a runaway yes and the prompt is back at once", async ({
  page,
}) => {
  await typeLine(page, `export PS1='${PROMPT}$ '`);
  const delays: number[] = [];
  for (let run = 0; run < 3; run += 1) {
    await typeLine(page, "clear");
    await typeLine(page, flood("y"));
    // Long enough for every buffer on the way to fill.
    await page.waitForTimeout(3_000);
    await armPromptTimer(page);
    await page.keyboard.press("Control+C");
    delays.push(await promptDelay(page));
  }
  console.log("Ctrl+C to prompt (ms):", delays.join(", "));
  expect(median(delays)).toBeLessThan(CTRL_C_TO_PROMPT_MS);
  await snap(page, "prompt-after-ctrl-c");
});

test("terminals flooding in hidden tabs leave the visible one smooth", async ({
  page,
}) => {
  test.setTimeout(180_000);
  const tabs = page.getByRole("tablist", { name: "Terminal tabs" });
  for (let i = 1; i < 10; i += 1) {
    await focusPane(page, 0);
    await page.keyboard.press("Control+Shift+Enter");
    await expect(tabs.getByRole("tab")).toHaveCount(i + 1);
    await allConnected(page, 1);
    await typeLine(page, flood(`h${i}`));
  }
  await tabs.getByRole("tab").first().click();
  await allConnected(page, 1);
  await page.waitForTimeout(3_000);

  const stop = await startFrames(page);
  await page.waitForTimeout(5_000);
  const frames = await stop();
  await focusPane(page, 0);
  const echo = await inputLatency(page, 5);
  console.log("visible tab beside 9 hidden floods:", { ...frames, echo });
  expect(frames.fps).toBeGreaterThanOrEqual(MIN_FPS);
  expect(median(echo)).toBeLessThan(150);
  expect(await panes(page).count()).toBe(1);

  for (let i = 9; i >= 1; i -= 1) {
    await tabs.getByRole("tab").nth(i).click();
    await focusPane(page, 0);
    await page.keyboard.press("Control+C");
  }
});
