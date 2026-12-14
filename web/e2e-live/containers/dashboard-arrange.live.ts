import type { Page } from "@playwright/test";
import { pageApi } from "../fixtures";
import { snap, snapOverlay } from "../snap";
import { expect, main, openTreeItem, test } from "../smoke";

type Stored = { key: string; value: { items: { key: string }[] } };

function cells(page: Page) {
  return main(page).locator("[data-test=dashboard-cell]");
}

function cell(page: Page, key: string) {
  return main(page).locator(
    `[data-test=dashboard-cell][data-cell-key="${key}"]`,
  );
}

function handle(page: Page, key: string) {
  return main(page).locator(
    `[data-test=dashboard-cell-arrange][data-cell-key="${key}"]`,
  );
}

async function order(page: Page): Promise<string[]> {
  return cells(page).evaluateAll((els) =>
    els.map((e) => e.getAttribute("data-cell-key") ?? ""),
  );
}

// The card's name, as its handle gives it to screen readers.
async function labelOf(page: Page, key: string): Promise<string> {
  const name = (await handle(page, key).getAttribute("aria-label")) ?? "";
  return name.replace(/^Move or resize /, "").replace(/, position .*$/, "");
}

async function widthOf(page: Page, key: string): Promise<number> {
  return (await cell(page, key).boundingBox())!.width;
}

async function heightOf(page: Page, key: string): Promise<number> {
  return (await cell(page, key).boundingBox())!.height;
}

// Drags a card by its handle onto the first card, the way a user does.
async function dragToFirst(page: Page, key: string): Promise<void> {
  await handle(page, key).scrollIntoViewIfNeeded();
  const target = (await cells(page).first().boundingBox())!;
  const from = (await handle(page, key).boundingBox())!;
  await page.mouse.move(from.x + from.width / 2, from.y + from.height / 2);
  await page.mouse.down();
  for (let i = 1; i <= 15; i++) {
    await page.mouse.move(
      from.x + (target.x + 60 - from.x) * (i / 15),
      from.y + (target.y + 20 - from.y) * (i / 15),
    );
    await page.waitForTimeout(40);
  }
  await page.mouse.up();
}

// Counts the inline transitions Sortable sets on cards while it animates them.
async function watchTransitions(page: Page): Promise<() => Promise<number>> {
  await page.evaluate(() => {
    const w = window as unknown as { __cardTransitions: number };
    w.__cardTransitions = 0;
    const grid = document.querySelector("[data-dashboard-grid]")!;
    new MutationObserver((records) => {
      for (const r of records) {
        const t = (r.target as HTMLElement).style.transition;
        if (t && t !== "none" && !/^0s/.test(t)) w.__cardTransitions++;
      }
    }).observe(grid, {
      subtree: true,
      attributes: true,
      attributeFilter: ["style"],
    });
  });
  return () =>
    page.evaluate(
      () =>
        (window as unknown as { __cardTransitions: number }).__cardTransitions,
    );
}

async function openOverview(page: Page): Promise<void> {
  await openTreeItem(page, "Overview");
  await expect(main(page).getByText("Environment").first()).toBeVisible({
    timeout: 30_000,
  });
}

// A reload leaves the connection waiting for Connect, as a user finds it.
async function reopen(page: Page): Promise<void> {
  await page.reload();
  await main(page)
    .getByRole("button", { name: "Connect", exact: true })
    .click();
  await openOverview(page);
}

async function savedLayout(page: Page, name: string): Promise<Stored[]> {
  const conns = await pageApi<{ id: string; name: string }[]>(
    page,
    "GET",
    "/connections",
  );
  const id = conns.find((c) => c.name === name)!.id;
  const list = await pageApi<{ items: Stored[] }>(
    page,
    "GET",
    `/connections/${id}/preferences?prefix=dashboard.`,
  );
  return list.items;
}

test("a dashboard is arranged by keyboard and mouse, kept across reloads, and reset", async ({
  page,
  connectLive,
}) => {
  test.setTimeout(180_000);
  await page.setViewportSize({ width: 1440, height: 1000 });
  const conn = await connectLive("docker");
  await openOverview(page);
  const start = await order(page);
  expect(start.length).toBeGreaterThan(2);
  const announcer = main(page).locator("[data-test=dashboard-announcer]");
  const fullWidth = await widthOf(page, start[0]);
  let layoutWrites = 0;
  page.on("request", (req) => {
    if (req.method() === "PUT" && /\/preferences\/dashboard\./.test(req.url()))
      layoutWrites++;
  });

  await test.step("arrange mode toggles", async () => {
    const arrange = main(page).getByRole("button", { name: "Arrange" });
    await expect(arrange).toHaveAttribute("aria-pressed", "false");
    await arrange.click();
    await expect(
      main(page).getByRole("button", { name: "Done" }),
    ).toHaveAttribute("aria-pressed", "true");
    await snap(page, "arrange-on");
  });

  await test.step("keyboard moves and resizes, keeping focus", async () => {
    const first = start[0];
    await handle(page, first).focus();
    await page.keyboard.press("ArrowDown");
    await expect
      .poll(() => order(page))
      .toEqual([start[1], first, ...start.slice(2)]);
    await expect(handle(page, first)).toBeFocused();
    await expect(announcer).toContainText(
      `moved to position 2 of ${start.length}`,
    );
    await page.keyboard.press("Shift+ArrowLeft");
    await expect(announcer).toContainText("half width");
    await expect.poll(() => widthOf(page, first)).toBeLessThan(fullWidth * 0.6);
    await page.keyboard.press("Shift+ArrowDown");
    await expect(announcer).toContainText("rows tall");
    await expect(cell(page, first)).toHaveAttribute("style", /height: \d+rem/);
  });

  await test.step("the menu offers the same commands", async () => {
    await page.keyboard.press("Enter");
    const moveFirst = page.getByRole("menuitem", { name: "Move first" });
    await expect(moveFirst).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(moveFirst).toBeHidden();
    await expect(handle(page, start[0])).toBeFocused();
    await page.keyboard.press("Enter");
    await expect(moveFirst).toBeVisible();
    const activeId = await page
      .getByRole("menu")
      .getAttribute("aria-activedescendant");
    expect(activeId).toBeTruthy();
    await expect(page.locator(`[id="${activeId}"]`)).toContainText(
      "Move first",
    );
    await snapOverlay(page, "arrange-menu");
    await moveFirst.click();
    await expect.poll(() => order(page)).toEqual(start);
  });

  await test.step("the mouse drags a card by its handle", async () => {
    const dragged = start[1];
    const name = await labelOf(page, dragged);
    expect(name).not.toBe("");
    await dragToFirst(page, dragged);
    await expect
      .poll(() => order(page))
      .toEqual([dragged, start[0], ...start.slice(2)]);
    await expect(announcer).toContainText(`${name} moved to position 1`);
  });

  await test.step("the grip resizes a card's height", async () => {
    const key = start[2];
    await expect(cell(page, key)).not.toHaveAttribute("style", /height:/);
    const before = await heightOf(page, key);
    const grip = cell(page, key).locator("[data-test=dashboard-cell-resize]");
    await grip.scrollIntoViewIfNeeded();
    const box = (await grip.boundingBox())!;
    await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
    await page.mouse.down();
    await page.mouse.move(box.x + 5, box.y + 120, { steps: 8 });
    await page.mouse.move(box.x + 5, box.y + 200, { steps: 8 });
    await page.mouse.up();
    await expect(cell(page, key)).toHaveAttribute("style", /height: \d+rem/);
    expect(await heightOf(page, key)).toBeGreaterThan(before + 100);
    await snap(page, "arranged");
  });

  await test.step("the layout is saved once, on Done, and survives a reload", async () => {
    const arranged = await order(page);
    expect(layoutWrites).toBe(0);
    await main(page).getByRole("button", { name: "Done" }).click();
    await expect
      .poll(async () =>
        (await savedLayout(page, conn.name)).map((p) =>
          p.value.items.map((i) => i.key).join(","),
        ),
      )
      .toEqual([arranged.join(",")]);
    expect(layoutWrites).toBe(1);
    await reopen(page);
    await expect.poll(() => order(page)).toEqual(arranged);
    expect(layoutWrites).toBe(1);
  });

  await test.step("reset restores the default and deletes the saved layout", async () => {
    await main(page).getByRole("button", { name: "Arrange" }).click();
    await main(page).getByRole("button", { name: "Reset layout" }).click();
    await expect.poll(() => order(page)).toEqual(start);
    await expect(
      main(page).getByRole("button", { name: "Reset layout" }),
    ).toHaveCount(0);
    await expect.poll(() => savedLayout(page, conn.name)).toEqual([]);
    for (const key of [start[0], start[2]])
      await expect(cell(page, key)).not.toHaveAttribute("style", /height:/);
    await expect
      .poll(() => widthOf(page, start[0]))
      .toBeGreaterThan(fullWidth * 0.95);
    await reopen(page);
    await expect.poll(() => order(page)).toEqual(start);
  });

  await test.step("reduced motion drops the drag animation", async () => {
    await main(page).getByRole("button", { name: "Arrange" }).click();
    // A drag with motion on shows the probe sees Sortable's animation.
    let transitions = await watchTransitions(page);
    await dragToFirst(page, start[1]);
    await expect
      .poll(() => order(page))
      .toEqual([start[1], start[0], ...start.slice(2)]);
    expect(await transitions()).toBeGreaterThan(0);

    await page.emulateMedia({ reducedMotion: "reduce" });
    transitions = await watchTransitions(page);
    await dragToFirst(page, start[0]);
    await expect.poll(() => order(page)).toEqual(start);
    expect(await transitions()).toBe(0);
    await main(page).getByRole("button", { name: "Done" }).click();
  });
});
