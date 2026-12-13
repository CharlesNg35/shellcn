import { statSync } from "node:fs";
import type { Page } from "@playwright/test";
import { expectNoA11yIssues } from "../a11y";
import { expandTree, expect, main, test } from "../smoke";

async function openRelationships(page: Page, db: string): Promise<void> {
  await expandTree(page, ["Databases"]);
  await main(page)
    .getByRole("treeitem", { name: db, exact: true })
    .first()
    .getByText(db, { exact: true })
    .first()
    .click();
  await main(page)
    .getByRole("tab", { name: /Relationships/ })
    .click();
  await expect(main(page).locator(".vue-flow__node").first()).toBeVisible({
    timeout: 60_000,
  });
}

function counts(page: Page) {
  return main(page).locator(`[data-test="graph-counts"]`);
}

async function findNode(page: Page, query: string, label: string) {
  await main(page).getByRole("combobox", { name: "Find node" }).fill(query);
  await page.getByRole("option").filter({ hasText: label }).first().click();
}

test("postgresql ER diagram: capped first paint, laid out, searchable", async ({
  page,
  connectLive,
}) => {
  await connectLive("postgresql");
  await openRelationships(page, "shop");

  await expect(main(page).locator(`[data-test="graph-cap"]`)).toContainText(
    "Showing 150 of 169 nodes",
  );
  await expect(counts(page)).toContainText("150 of 169 nodes");

  // Too large to fit legibly, so it opens on the most connected table at a
  // readable zoom; fitting it shows the whole layout.
  const zoom = await main(page)
    .locator(".vue-flow__viewport")
    .evaluate((v) => new DOMMatrix(getComputedStyle(v).transform).a);
  expect(zoom).toBeGreaterThanOrEqual(0.75);
  await main(page).getByRole("button", { name: "Fit View" }).click();
  await expect
    .poll(() => main(page).locator(".vue-flow__node").count())
    .toBeGreaterThan(100);

  const transforms = await main(page)
    .locator(".vue-flow__node")
    .evaluateAll((nodes) =>
      nodes.map((n) => (n as HTMLElement).style.transform),
    );
  expect(new Set(transforms).size).toBeGreaterThan(100);

  await findNode(page, "orders", "public.orders");
  const orders = main(page).locator('.vue-flow__node[data-id="public.orders"]');
  await expect(orders).toBeFocused();
  await expect(orders.locator(".record-pk")).toBeVisible();
  await expect(
    orders.locator('.vue-flow__handle[data-handleid="out:customer_id"]'),
  ).toHaveCount(1);
  const details = main(page).getByRole("region", { name: "Node details" });
  await expect(details).toContainText("public.customers");
  await expect(details).toContainText("customer_id → id");

  await details.getByRole("button", { name: /public\.customers/ }).click();
  await expect(
    main(page).locator('.vue-flow__node[data-id="public.customers"]'),
  ).toBeFocused();
  await page.keyboard.press("Escape");

  await main(page).getByRole("button", { name: "sibling_id" }).click();
  await expect(counts(page)).toContainText("122 edges");
  await main(page).getByRole("button", { name: "sibling_id" }).click();
  await expect(counts(page)).toContainText("161 edges");

  await main(page).getByRole("button", { name: "Show all 169" }).click();
  await expect(counts(page)).toContainText("169 nodes");
  await expect(main(page).locator(`[data-test="graph-cap"]`)).toHaveCount(0);

  await main(page).getByRole("button", { name: "List", exact: true }).click();
  await expect(
    main(page)
      .getByRole("row")
      .filter({ hasText: "analytics.revenue_by_country" }),
  ).toBeVisible();
  await findNode(page, "shipment_ev", "erd.shipment_events");
  await expect(details).toContainText("erd.shipments");
  await expect(details).toContainText("region, seq");
  await main(page)
    .getByRole("button", { name: "Diagram", exact: true })
    .click();
  await expect(main(page).locator(".vue-flow__node").first()).toBeVisible();

  const download = page.waitForEvent("download");
  await main(page).getByRole("button", { name: "Export graph" }).click();
  await page.getByRole("menuitem", { name: "PNG" }).click();
  const file = await download;
  expect(file.suggestedFilename()).toBe("shop.png");
  const path = await file.path();
  expect(statSync(path).size).toBeGreaterThan(100_000);
});

test("postgresql ER diagram: keyboard selects nodes", async ({
  page,
  connectLive,
}) => {
  await connectLive("postgresql");
  await openRelationships(page, "shop");
  await findNode(page, "customers", "public.customers");
  const node = main(page).locator(
    '.vue-flow__node[data-id="public.customers"]',
  );
  await expect(node).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(
    main(page).getByRole("region", { name: "Node details" }),
  ).toHaveCount(0);
  await node.focus();
  await page.keyboard.press("Enter");
  await expect(
    main(page).getByRole("region", { name: "Node details" }),
  ).toContainText("public.customers");
});

test("postgresql ER diagram: one tab stop, arrow navigation, zoom keys and a focus ring", async ({
  page,
  connectLive,
}, testInfo) => {
  await connectLive("postgresql");
  await openRelationships(page, "shop");
  const stops = main(page).locator('.vue-flow__node[tabindex="0"]');
  await expect(stops).toHaveCount(1);
  const scale = () =>
    main(page)
      .locator(".vue-flow__viewport")
      .evaluate((v) => new DOMMatrix(getComputedStyle(v).transform).a);
  const focusedId = () =>
    page.evaluate(() => document.activeElement?.getAttribute("data-id"));

  await page.keyboard.press("Shift");
  await stops.focus();
  const first = await focusedId();
  expect(first).toBeTruthy();
  await expect(main(page).locator(".vue-flow__node:focus-visible")).toHaveCSS(
    "outline-style",
    "solid",
  );

  for (const key of ["ArrowRight", "ArrowDown", "ArrowLeft"]) {
    const before = await focusedId();
    await page.keyboard.press(key);
    await expect.poll(focusedId).not.toBe(before);
  }
  const current = await focusedId();
  await expect(stops).toHaveCount(1);
  await expect(stops).toHaveAttribute("data-id", current!);

  await page.keyboard.press("Enter");
  await expect(
    main(page).getByRole("region", { name: "Node details" }),
  ).toContainText(current!);

  for (const theme of ["light", "dark"]) {
    await page.evaluate(
      (dark) => document.documentElement.classList.toggle("dark", dark),
      theme === "dark",
    );
    await main(page).locator(`.vue-flow__node[data-id="${current}"]`).focus();
    await main(page).screenshot({
      path: testInfo.outputPath(`graph-keyboard.${theme}.png`),
    });
  }
  await page.evaluate(() => document.documentElement.classList.remove("dark"));

  const start = await scale();
  await page.keyboard.press("+");
  await expect.poll(scale).toBeGreaterThan(start);
  const zoomed = await scale();
  await page.keyboard.press("-");
  await expect.poll(scale).toBeLessThan(zoomed);
  await page.keyboard.press("Shift+0");
  await expect.poll(scale).toBeLessThan(0.3);
  await page.keyboard.press("0");
  await expect.poll(scale).toBeGreaterThanOrEqual(0.75);
});

function graphHelpers(page: Page) {
  const canvas = main(page).locator(".vue-flow").first();
  const scale = () =>
    main(page)
      .locator(".vue-flow__viewport")
      .evaluate((v) => new DOMMatrix(getComputedStyle(v).transform).a);
  const focused = () =>
    page.evaluate(() => {
      const el = document.activeElement;
      return el?.classList.contains("vue-flow__node")
        ? el.getAttribute("data-id")
        : (el?.tagName ?? null);
    });
  // The visible node nearest the canvas's right edge.
  const edgeNode = async () => {
    const frame = (await canvas.boundingBox())!;
    const boxes = await main(page)
      .locator(".vue-flow__node")
      .evaluateAll((nodes) =>
        nodes.map((n) => {
          const r = n.getBoundingClientRect();
          return {
            id: n.getAttribute("data-id")!,
            right: r.right,
            left: r.left,
          };
        }),
      );
    const inside = boxes.filter(
      (b) => b.left >= frame.x && b.right <= frame.x + frame.width,
    );
    inside.sort((a, b) => b.right - a.right);
    return main(page).locator(`.vue-flow__node[data-id="${inside[0].id}"]`);
  };
  const tabIntoGraph = async () => {
    await main(page).getByRole("combobox", { name: "Find node" }).focus();
    for (let i = 0; i < 20; i++) {
      await page.keyboard.press("Tab");
      const inGraph = await page.evaluate(() =>
        Boolean(
          document.activeElement?.closest(".vue-flow__node") ||
          document.activeElement?.classList.contains("graph-frame"),
        ),
      );
      if (inGraph) return i + 1;
    }
    return -1;
  };
  const transform = () =>
    main(page)
      .locator(".vue-flow__viewport")
      .evaluate((v) => getComputedStyle(v).transform);
  // Drags the empty pane (not a node, the minimap or the controls) by dx.
  const panBy = async (dx: number) => {
    const frame = (await canvas.boundingBox())!;
    const start = await page.evaluate(
      ({ x, y, w, h }) => {
        for (let fy = 0.2; fy < 0.9; fy += 0.05) {
          for (let fx = 0.05; fx < 0.2; fx += 0.03) {
            const px = x + w * fx;
            const py = y + h * fy;
            const el = document.elementFromPoint(px, py);
            if (
              el?.closest(".vue-flow") &&
              !el.closest(
                ".vue-flow__node, .vue-flow__minimap, .vue-flow__controls, .vue-flow__panel",
              )
            )
              return { px, py };
          }
        }
        return null;
      },
      { x: frame.x, y: frame.y, w: frame.width, h: frame.height },
    );
    expect(start).not.toBeNull();
    await page.mouse.move(start!.px, start!.py);
    await page.mouse.down();
    await page.mouse.move(start!.px + dx, start!.py, { steps: 10 });
    await page.mouse.up();
  };
  return {
    canvas,
    scale,
    transform,
    focused,
    edgeNode,
    tabIntoGraph,
    panBy,
  };
}

test("postgresql ER diagram: focus and the tab stop survive zooming and panning a node out of view", async ({
  page,
  connectLive,
}, testInfo) => {
  await connectLive("postgresql");
  await openRelationships(page, "shop");
  const g = graphHelpers(page);
  const stops = main(page).locator('.vue-flow__node[tabindex="0"]');

  await main(page).getByRole("button", { name: "Fit View" }).click();
  await expect.poll(g.scale).toBeLessThan(0.3);
  const node = await g.edgeNode();
  const id = await node.getAttribute("data-id");
  await page.keyboard.press("Shift");
  await node.focus();
  for (let i = 0; i < 8; i++) {
    const before = await g.scale();
    await page.keyboard.press("+");
    await expect.poll(g.scale).toBeGreaterThan(before);
    await expect.poll(g.focused).toBe(id);
  }
  await expect(stops).toHaveCount(1);
  await page.screenshot({ path: testInfo.outputPath("zoomed-on-node.png") });

  const frame = (await g.canvas.boundingBox())!;
  const zoomedNode = main(page).locator(`.vue-flow__node[data-id="${id}"]`);
  for (let i = 0; i < 4 && (await zoomedNode.count()) > 0; i++) {
    await g.panBy(frame.width * 0.75);
  }
  await expect(zoomedNode).toHaveCount(0);
  // Exactly one stop: a node on screen, or the frame while none holds it.
  await expect
    .poll(() =>
      main(page)
        .locator('.vue-flow__node[tabindex="0"], .graph-frame[tabindex="0"]')
        .count(),
    )
    .toBe(1);
  expect(await g.tabIntoGraph()).toBeGreaterThan(0);
  await expect.poll(g.focused).toMatch(/\./);
  const landed = await g.focused();
  expect(landed).not.toBe(id);

  await page.keyboard.press("Enter");
  const details = main(page).getByRole("region", { name: "Node details" });
  await expect(details).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(details).toHaveCount(0);
  await expect.poll(g.focused).toBe(landed);
});

test("postgresql ER diagram: the frame takes the tab stop while no node holds it, and focusing it brings the node back", async ({
  page,
  connectLive,
}) => {
  await connectLive("postgresql");
  await openRelationships(page, "shop");
  const g = graphHelpers(page);
  await main(page).getByRole("button", { name: "Fit View" }).click();
  await expect.poll(g.scale).toBeLessThan(0.3);
  const frame = (await g.canvas.boundingBox())!;
  const mounted = main(page).locator(".vue-flow__node");
  for (let i = 0; i < 8 && (await mounted.count()) > 0; i++) {
    await g.panBy(frame.width * 0.75);
  }
  await expect(mounted).toHaveCount(0);
  await expect(main(page).locator(".graph-frame")).toHaveAttribute(
    "tabindex",
    "0",
  );

  expect(await g.tabIntoGraph()).toBeGreaterThan(0);
  await expect.poll(g.focused).toMatch(/^(?!BODY$|DIV$|null$).+\./);
  await expect(main(page).locator(".graph-frame")).not.toHaveAttribute(
    "tabindex",
    "0",
  );
});

test("postgresql ER diagram: the selected node is outlined in primary in both themes, and a resized panel refits until the user moves", async ({
  page,
  connectLive,
}, testInfo) => {
  await connectLive("postgresql");
  await openRelationships(page, "shop");
  const g = graphHelpers(page);
  const node = await g.edgeNode();
  await node.click();
  const record = node.locator(".record-node");
  await expect(record).toHaveCSS("border-top-color", "rgb(37, 99, 235)");
  await page.evaluate(() => document.documentElement.classList.add("dark"));
  await expect(record).toHaveCSS("border-top-color", "rgb(96, 165, 250)");
  const background = await main(page)
    .locator(".graph-canvas")
    .evaluate((el) => {
      const probe = document.createElement("div");
      probe.style.color = "var(--p-surface-950)";
      el.appendChild(probe);
      const want = getComputedStyle(probe).color;
      probe.remove();
      return { want, got: getComputedStyle(el).backgroundColor };
    });
  expect(background.got).toBe(background.want);
  await expect(main(page).locator(".vue-flow__minimap")).not.toHaveCSS(
    "background-color",
    "rgb(255, 255, 255)",
  );
  await main(page).screenshot({
    path: testInfo.outputPath("selected-dark.png"),
  });
  await page.evaluate(() => document.documentElement.classList.remove("dark"));
  const dimmed = main(page)
    .locator(".vue-flow__node")
    .filter({
      has: page.locator(".record-node:not(.record-node-selected)"),
    });
  await expect(dimmed.first()).toHaveCSS("opacity", "1");
  await expectNoA11yIssues(page, "ER diagram with a node selected", {
    include: ".graph-canvas",
  });
  await page.evaluate(() => document.documentElement.classList.remove("dark"));
  await page.keyboard.press("Escape");

  const size = page.viewportSize()!;
  const before = await g.transform();
  await page.setViewportSize({ width: 1100, height: size.height - 150 });
  await expect.poll(g.transform).not.toBe(before);
  await page.setViewportSize(size);
  await expect.poll(g.transform).toBe(before);

  await g.panBy(120);
  const moved = await g.transform();
  expect(moved).not.toBe(before);
  await page.setViewportSize({ width: 1100, height: size.height - 150 });
  await page.waitForTimeout(500);
  expect(await g.transform()).toBe(moved);
  await page.setViewportSize(size);
});

// Ends of every edge drawn inside the pane that do not sit on an anchor of
// a mounted node, in screen pixels.
async function detachedEdgeEnds(page: Page): Promise<string[]> {
  return main(page)
    .locator(".vue-flow")
    .evaluate((flow) => {
      const pane = flow.getBoundingClientRect();
      const inside = (p: DOMPoint) =>
        p.x > pane.left + 24 &&
        p.x < pane.right - 24 &&
        p.y > pane.top + 24 &&
        p.y < pane.bottom - 24;
      const anchors = [...flow.querySelectorAll(".vue-flow__handle")].map(
        (h) => {
          const r = h.getBoundingClientRect();
          const source = h.classList.contains("source");
          return { x: source ? r.right : r.left, y: r.top + r.height / 2 };
        },
      );
      const misses: string[] = [];
      for (const path of flow.querySelectorAll<SVGPathElement>(
        ".vue-flow__edge-path",
      )) {
        const ctm = path.getScreenCTM();
        if (!ctm) continue;
        const ends = [0, path.getTotalLength()].map((at) =>
          path.getPointAtLength(at).matrixTransform(ctm),
        );
        for (const p of ends) {
          if (!inside(p)) continue;
          const hit = anchors.some(
            (a) => Math.abs(a.x - p.x) < 1.5 && Math.abs(a.y - p.y) < 1.5,
          );
          if (!hit) misses.push(`${Math.round(p.x)},${Math.round(p.y)}`);
        }
      }
      return misses;
    });
}

test("postgresql ER diagram: expanding mounts only on-screen nodes, edges stay on their anchors", async ({
  page,
  connectLive,
}) => {
  await connectLive("postgresql");
  await openRelationships(page, "shop");
  await expect(counts(page)).toContainText("150 of 169 nodes");

  await main(page)
    .locator(".vue-flow")
    .evaluate((flow) => {
      const w = window as unknown as { peakMounted: number };
      w.peakMounted = 0;
      const count = () => {
        w.peakMounted = Math.max(
          w.peakMounted,
          flow.querySelectorAll(".vue-flow__node").length,
        );
      };
      count();
      new MutationObserver(count).observe(flow, {
        childList: true,
        subtree: true,
      });
    });
  await main(page).getByRole("button", { name: "Show all 169" }).click();
  await expect(counts(page)).toContainText("169 nodes");
  await expect(
    main(page).locator(`[data-test="graph-laying-out"]`),
  ).toHaveCount(0);

  const peak = await page.evaluate(
    () => (window as unknown as { peakMounted: number }).peakMounted,
  );
  expect(peak).toBeLessThan(80);
  await expect.poll(() => detachedEdgeEnds(page)).toEqual([]);

  await main(page).getByRole("button", { name: "Fit View" }).click();
  await expect
    .poll(() => main(page).locator(".vue-flow__node").count())
    .toBeGreaterThan(100);
  await expect.poll(() => detachedEdgeEnds(page)).toEqual([]);
});
