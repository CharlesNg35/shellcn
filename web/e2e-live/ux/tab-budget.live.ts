import type { Page } from "@playwright/test";
import { expect, main, test } from "../smoke";
import { IMAGE, ensure } from "../containers/logTargets";
import { openContainerTab } from "../observability";
import { terminalFind, typeInTerminal } from "../terminal-helpers";

// Hidden tabs stay in the DOM, so only the visible terminal's status counts.
async function visibleConnected(page: Page): Promise<void> {
  await expect(
    main(page).locator('[data-test="terminal-status"]:visible'),
  ).toHaveText("Connected", { timeout: 20_000 });
}

const TABS = Array.from(
  { length: 10 },
  (_, i) => `live-tab-${String(i + 1).padStart(2, "0")}`,
);

test.describe("hidden tab budget", () => {
  test.beforeAll(() => {
    for (const name of TABS) ensure("docker", name, [IMAGE, "sleep", "86400"]);
  });

  test("ten exec tabs warn once over the budget and none of them is reset", async ({
    page,
    connectLive,
  }) => {
    test.setTimeout(240_000);
    await page.addInitScript(() => {
      const seen: string[] = [];
      (window as unknown as { __toasts: string[] }).__toasts = seen;
      new MutationObserver((records) => {
        for (const r of records) {
          for (const node of r.addedNodes) {
            if (!(node instanceof HTMLElement)) continue;
            const alerts = node.matches('[role="alert"]')
              ? [node]
              : [...node.querySelectorAll<HTMLElement>('[role="alert"]')];
            for (const a of alerts) seen.push(a.textContent ?? "");
          }
        }
      }).observe(document, { childList: true, subtree: true });
    });
    const budgetToasts = () =>
      page.evaluate(
        () =>
          (window as unknown as { __toasts: string[] }).__toasts.filter((t) =>
            /holding live sessions/.test(t),
          ).length,
      );

    await connectLive("docker");
    await openContainerTab(page, TABS[0], "Exec");
    await visibleConnected(page);
    await typeInTerminal(
      page,
      "i=0; while :; do i=$((i+1)); echo tick-$((i*1)); sleep 0.2; done",
    );
    for (const name of TABS.slice(1)) {
      await openContainerTab(page, name, "Exec");
      await visibleConnected(page);
    }
    await expect.poll(budgetToasts, { timeout: 10_000 }).toBe(1);

    // Back on the first tab: the same session kept running the whole time.
    await openContainerTab(page, TABS[0], "Exec");
    await visibleConnected(page);
    await terminalFind(page, "tick-60");
    expect(await budgetToasts()).toBe(1);
  });
});
