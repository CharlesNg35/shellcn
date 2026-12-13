import type { Locator, Page } from "@playwright/test";
import { snap } from "../snap";
import { expect, main, test } from "../smoke";

function card(page: Page, label: string): Locator {
  return main(page).locator(
    `[data-test=dashboard-layout-item]:has([data-test=dashboard-cell][aria-label="${label}"])`,
  );
}

async function box(item: Locator) {
  const b = await item.boundingBox();
  if (!b) throw new Error("card not laid out");
  return b;
}

async function order(page: Page): Promise<string[]> {
  const cards = main(page).locator("[data-test=dashboard-layout-item]");
  const placed = await cards.evaluateAll((els) =>
    els.map((el) => {
      const r = el.getBoundingClientRect();
      const label =
        el
          .querySelector("[data-test=dashboard-cell]")
          ?.getAttribute("aria-label") ?? "";
      return { label, top: Math.round(r.top), left: Math.round(r.left) };
    }),
  );
  return placed
    .sort((a, b) => a.top - b.top || a.left - b.left)
    .map((p) => p.label);
}

test.describe("dashboard layout", () => {
  test("cards move and resize by keyboard and by drag, persist per user, and reset", async ({
    page,
    connectLive,
  }) => {
    test.setTimeout(240_000);
    await page.setViewportSize({ width: 1440, height: 900 });
    await connectLive("server_monitor");
    const cpu = card(page, "CPU & Memory");
    const throughput = card(page, "Throughput");
    await expect(cpu).toBeVisible({ timeout: 30_000 });
    await expect(
      main(page).locator("[data-test=dashboard-reset-layout]"),
    ).toHaveCount(0);
    const start = await order(page);
    expect(start.indexOf("CPU & Memory")).toBeLessThan(
      start.indexOf("Throughput"),
    );
    await snap(page, "dashboard-layout-default");

    // Keyboard: the grip is a focusable button; arrows move, Shift resizes.
    const grip = cpu.locator("[data-test=dashboard-cell-arrange]");
    await grip.focus();
    await expect(grip).toBeFocused();
    await page.keyboard.press("ArrowRight");
    await expect
      .poll(async () => (await box(cpu)).x)
      .toBeGreaterThan((await box(throughput)).x);
    await expect(
      main(page).locator("[data-test=dashboard-announce]"),
    ).toContainText("CPU & Memory moved to column");
    await expect(grip).toBeFocused();
    const before = (await box(cpu)).width;
    await page.keyboard.press("Shift+ArrowLeft");
    await expect.poll(async () => (await box(cpu)).width).toBeLessThan(before);
    await expect(
      main(page).locator("[data-test=dashboard-announce]"),
    ).toContainText("columns wide");
    await snap(page, "dashboard-layout-keyboard");

    // The arrangement survives a reload.
    const arranged = await order(page);
    await page.reload();
    await main(page)
      .getByRole("button", { name: "Connect", exact: true })
      .click();
    await expect(cpu).toBeVisible({ timeout: 30_000 });
    await expect.poll(() => order(page)).toEqual(arranged);
    await expect(
      main(page).locator("[data-test=dashboard-reset-layout]"),
    ).toBeVisible();

    // Drag by the grip: Throughput (now on the left) goes to the right column.
    const handle = throughput.locator("[data-test=dashboard-cell-arrange]");
    const fromX = (await box(throughput)).x;
    const from = await box(handle);
    const to = await box(cpu);
    await page.mouse.move(from.x + from.width / 2, from.y + from.height / 2);
    await page.mouse.down();
    await page.mouse.move(to.x + to.width - 20, to.y + 20, { steps: 12 });
    await page.mouse.up();
    await expect
      .poll(async () => (await box(throughput)).x)
      .toBeGreaterThan(fromX + 200);
    await snap(page, "dashboard-layout-dragged");

    await main(page).locator("[data-test=dashboard-reset-layout]").click();
    await expect.poll(() => order(page)).toEqual(start);
    await expect(
      main(page).locator("[data-test=dashboard-reset-layout]"),
    ).toHaveCount(0);
  });

  test("a narrow dashboard stacks in one column without arrange handles", async ({
    page,
    connectLive,
  }) => {
    await connectLive("server_monitor");
    await expect(card(page, "CPU & Memory")).toBeVisible({ timeout: 30_000 });
    await page.setViewportSize({ width: 700, height: 900 });
    await expect(
      main(page).locator("[data-test=dashboard-cell-arrange]").first(),
    ).toBeHidden();
    await snap(page, "dashboard-layout-narrow");
  });

  for (const motion of ["no-preference", "reduce"] as const) {
    test(`cards animate while dragged only without reduced motion (${motion})`, async ({
      page,
      connectLive,
    }) => {
      await page.setViewportSize({ width: 1440, height: 900 });
      await page.emulateMedia({ reducedMotion: motion });
      await connectLive("server_monitor");
      const layout = main(page).locator("[data-test=dashboard-layout]");
      const cpu = card(page, "CPU & Memory");
      await expect(cpu).toBeVisible({ timeout: 30_000 });
      // A card growing with its content never animates.
      await expect(layout).not.toHaveClass(/grid-stack-animate/);
      const grip = await box(cpu.locator("[data-test=dashboard-cell-arrange]"));
      await page.mouse.move(grip.x + grip.width / 2, grip.y + grip.height / 2);
      await page.mouse.down();
      await page.mouse.move(grip.x + 300, grip.y + 10, { steps: 6 });
      if (motion === "reduce") {
        await expect(layout).not.toHaveClass(/grid-stack-animate/);
      } else {
        await expect(layout).toHaveClass(/grid-stack-animate/);
      }
      await page.mouse.up();
      await expect(layout).not.toHaveClass(/grid-stack-animate/);
      await main(page).locator("[data-test=dashboard-reset-layout]").click();
    });
  }
});
