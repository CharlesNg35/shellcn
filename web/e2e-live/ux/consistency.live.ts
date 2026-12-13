import type { Locator, Page } from "@playwright/test";
import { docker, targetContainer } from "../docker";
import { liveShot } from "../screens";
import {
  expandTree,
  expect,
  expectRow,
  grid,
  main,
  openTreeItem,
  test,
} from "../smoke";

const WIDTHS = [1280, 1920];

async function shots(page: Page, name: string): Promise<void> {
  for (const width of WIDTHS) {
    await page.setViewportSize({ width, height: 900 });
    await liveShot(page, `${name}-${width}`);
  }
  await page.setViewportSize({ width: 1280, height: 900 });
}

function detailHeader(page: Page): Locator {
  return main(page).locator("header").last();
}

// A solid button carries no border class; outlined and text buttons do.
async function solidButtons(scope: Locator): Promise<string[]> {
  return scope
    .getByRole("button")
    .evaluateAll((els) =>
      els
        .filter((el) => !/\bborder\b/.test(el.className))
        .map((el) => el.getAttribute("aria-label") ?? el.textContent ?? ""),
    );
}

// The connection title and the header bar never overlap: the title ellipsizes
// and the bar's actions fold to icons that keep their accessible names.
async function expectHeaderClear(page: Page): Promise<void> {
  const title = main(page).locator('[data-test="connection-title"]');
  const bar = main(page).locator('[data-test="connection-header-bar"]');
  await expect(async () => {
    const t = await title.boundingBox();
    const b = await bar.boundingBox();
    expect(t && b).toBeTruthy();
    expect(t!.x + t!.width).toBeLessThanOrEqual(b!.x + 0.5);
  }).toPass({ timeout: 5_000 });
  const h1 = title.locator("h1");
  const clipped = await h1.evaluate((el) => {
    const s = getComputedStyle(el);
    return {
      overflows: el.scrollWidth > el.clientWidth,
      ellipsis: s.textOverflow === "ellipsis" && s.overflowX === "hidden",
      width: el.clientWidth,
    };
  });
  if (clipped.overflows) expect(clipped.ellipsis).toBe(true);
  expect(clipped.width).toBeGreaterThan(80);
  for (const name of ["Cluster Shell", "Apply YAML"]) {
    await expect(bar.getByRole("button", { name })).toBeVisible();
  }
}

async function openRow(page: Page, text: string): Promise<void> {
  await grid(page)
    .getByRole("row")
    .filter({ hasText: text })
    .first()
    .getByRole("gridcell")
    .nth(1)
    .click();
}

test("docker: one primary per toolbar, quiet detail header, dense overview with links", async ({
  page,
  connectLive,
}) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await connectLive("docker");
  await openTreeItem(page, "Images");
  await expectRow(page, "alpine");
  const toolbar = main(page)
    .getByRole("button", { name: "Pull image" })
    .locator("xpath=..");
  expect(await solidButtons(toolbar)).toEqual(["Pull image"]);
  await expect(
    main(page).getByRole("button", { name: "Prune dangling" }),
  ).toHaveAttribute("data-p-severity", "danger");
  await shots(page, "docker-images-toolbar");

  await openTreeItem(page, "Containers");
  await expectRow(page, "live-logger");
  await openRow(page, "live-logger");
  const header = detailHeader(page);
  await expect(header.getByRole("button", { name: "Remove" })).toBeVisible({
    timeout: 20_000,
  });
  expect(await solidButtons(header)).toEqual([]);
  const labels = await header
    .getByRole("button")
    .evaluateAll((els) => els.map((el) => el.getAttribute("aria-label")));
  expect(labels.at(-1)).toBe("Remove");

  const fields = main(page).locator("[data-field]");
  await expect(fields.filter({ hasText: "live-logger" }).first()).toBeVisible({
    timeout: 20_000,
  });
  const health = fields.filter({
    has: page.getByText("Health", { exact: true }),
  });
  await expect(health.locator("dd")).toHaveText("—No value");
  const started = main(page)
    .locator("[data-field]")
    .filter({ has: page.getByText("Started", { exact: true }) })
    .locator("time");
  await expect(started).toHaveText(/ago|just now/);
  await expect(started).toHaveAttribute("title", /\d/);
  await shots(page, "docker-container-overview");

  await main(page)
    .getByRole("button", { name: /^Open .*alpine/ })
    .first()
    .click();
  await expect(detailHeader(page).getByRole("heading")).toContainText(
    "alpine",
    { timeout: 20_000 },
  );
  await shots(page, "docker-image-from-link");
});

test("kubernetes: labelled header actions, owner and node links, privileged debug confirm", async ({
  page,
  connectLive,
}) => {
  await page.setViewportSize({ width: 1920, height: 900 });
  await connectLive("kubernetes");
  await expect(
    main(page).getByRole("button", { name: "Cluster Shell" }),
  ).toHaveText("Cluster Shell");
  await expect(
    main(page).getByRole("button", { name: "Apply YAML" }),
  ).toHaveText("Apply YAML");
  await expectHeaderClear(page);
  for (const width of [1280, 1024]) {
    await page.setViewportSize({ width, height: 900 });
    await expectHeaderClear(page);
    await liveShot(page, `k8s-connection-header-${width}`);
  }
  await page.setViewportSize({ width: 1280, height: 900 });

  await expandTree(page, ["Workloads"]);
  await openTreeItem(page, "Pods");
  await expectRow(page, "live-web");
  await openRow(page, "live-web");
  const debug = detailHeader(page).getByRole("button", { name: "Debug" });
  await expect(debug).toBeVisible({ timeout: 20_000 });
  expect(await solidButtons(detailHeader(page))).toEqual([]);
  await expect(
    main(page).getByRole("button", { name: /^Open ReplicaSet\/live-web-/ }),
  ).toBeVisible({ timeout: 20_000 });
  await shots(page, "k8s-pod-overview");

  await debug.click();
  const dialog = page.getByRole("dialog");
  const confirm = dialog.getByRole("button", { name: "Debug", exact: true });
  await expect(confirm).toHaveAttribute("data-p-severity", "danger");
  await expect(confirm).toBeDisabled();
  await expect(dialog.getByText(/Type .* to confirm/)).toBeVisible();
  await shots(page, "k8s-pod-debug-confirm");
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(dialog).toBeHidden();

  await main(page)
    .getByRole("button", { name: /^Open ReplicaSet\/live-web-/ })
    .click();
  await expect(detailHeader(page).getByRole("heading")).toContainText(
    "live-web-",
    { timeout: 20_000 },
  );
  await shots(page, "k8s-replicaset-from-owner-link");
});

for (const protocol of ["postgresql", "mysql"] as const) {
  test(`${protocol}: table header shows rename and a danger zone menu`, async ({
    page,
    connectLive,
  }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await connectLive(protocol);
    await expandTree(
      page,
      protocol === "postgresql"
        ? ["Databases", "shop", "public"]
        : ["Databases", "shop"],
    );
    await openTreeItem(page, "customers");
    await expectRow(page, "user1@example.test");
    const header = detailHeader(page);
    const labels = await header
      .getByRole("button")
      .evaluateAll((els) => els.map((el) => el.getAttribute("aria-label")));
    expect(labels).toEqual(["Rename table", "Danger zone"]);
    await expect(
      header.getByRole("button", { name: "Danger zone" }),
    ).toHaveAttribute("data-p-severity", "danger");
    await header.getByRole("button", { name: "Danger zone" }).click();
    await expect(
      page.getByRole("menuitem", { name: "Drop table" }),
    ).toBeVisible();
    await shots(page, `${protocol}-table-header`);
    await page.keyboard.press("Escape");
  });
}

test("postgresql grid shows old and epoch dates as stored", async ({
  page,
  connectLive,
}) => {
  const psql = (sql: string) =>
    docker(
      "exec",
      targetContainer("postgres"),
      "psql",
      "-U",
      "postgres",
      "-d",
      "shop",
      "-tAc",
      sql,
    );
  psql(
    "DROP TABLE IF EXISTS live_dates; CREATE TABLE live_dates (id int PRIMARY KEY, born date, seen timestamptz, first date); INSERT INTO live_dates VALUES (1, '1965-04-02', '1970-01-01 00:00:00+00', '0001-01-01')",
  );
  try {
    await page.setViewportSize({ width: 1280, height: 900 });
    await connectLive("postgresql");
    await expandTree(page, ["Databases", "shop", "public"]);
    await openTreeItem(page, "live_dates");
    const cells = grid(page).getByRole("row").nth(1).getByRole("gridcell");
    await expect(cells.filter({ hasText: "1965-04-02" })).toHaveCount(1, {
      timeout: 20_000,
    });
    await expect(cells.filter({ hasText: "0001-01-01" })).toHaveCount(1);
    await expect(cells.filter({ hasText: /1969|1970/ })).toHaveCount(1);
    await expect(cells.filter({ hasText: /^—$/ })).toHaveCount(0);
    await shots(page, "postgresql-old-dates");
  } finally {
    psql("DROP TABLE IF EXISTS live_dates");
  }
});
