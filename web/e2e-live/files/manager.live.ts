import type { Page } from "@playwright/test";
import { docker, targetContainer } from "../docker";
import { uniqueName } from "../fixtures";
import { snap, snapCurrent } from "../snap";
import { expect, main, test } from "../smoke";
import { confirmAccess, openFolder, selectionAction } from "./browser";

function sh(script: string): string {
  return docker("exec", targetContainer("sftp"), "sh", "-c", script).trim();
}

function row(page: Page, name: string) {
  return main(page).getByRole("row", { name, exact: true });
}

async function seed(page: Page, work: string): Promise<string> {
  const dir = `/home/tester/data/${work}`;
  sh(
    `mkdir -p ${dir}/alpha/deeper ${dir}/beta && printf 'hello' > ${dir}/a.txt && head -c 2048 /dev/zero > ${dir}/b.bin && printf '{}' > ${dir}/c.json && ln -sf a.txt ${dir}/link && echo x > ${dir}/alpha/inner.txt && chown -R tester ${dir}`,
  );
  await openFolder(page, "data");
  await openFolder(page, work);
  return dir;
}

for (const width of [1280, 1440, 1920]) {
  test(`files: the manager at ${width}px keeps the preview closed until asked for`, async ({
    page,
    connectLive,
  }) => {
    await page.setViewportSize({ width, height: 900 });
    await connectLive("sftp");
    await seed(page, uniqueName(`look${width}`));

    await row(page, "a.txt").click();
    await expect(
      main(page).getByRole("button", { name: "Close preview" }),
    ).toHaveCount(0);
    // Kind and size columns line up with their header, and links name their target.
    await expect(
      main(page).getByRole("columnheader", { name: /kind/i }),
    ).toBeVisible();
    await expect(row(page, "link")).toContainText("→ a.txt");
    await expect(row(page, "c.json")).toContainText("JSON");
    await snap(page, `list-${width}`);

    await main(page).getByRole("button", { name: "Show preview pane" }).click();
    await expect(main(page).getByText("hello").first()).toBeVisible();
    const pane = await main(page)
      .getByRole("button", { name: "Close preview" })
      .evaluate(
        (el) => el.closest("[data-pc-name=splitterpanel]")!.clientWidth,
      );
    // A sensible share of the width, not most of it.
    expect(pane / width).toBeLessThan(0.45);
    await snap(page, `preview-${width}`);

    expect(
      await page.evaluate(() => localStorage.getItem("shellcn.files.preview")),
    ).toBe("true");
  });
}

test("files: back, forward, up and bookmarks", async ({
  page,
  connectLive,
}) => {
  await connectLive("sftp");
  const work = uniqueName("nav");
  await seed(page, work);
  const crumbs = main(page).getByRole("navigation", { name: "Breadcrumb" });

  await row(page, "alpha").click();
  await row(page, "deeper").click();
  await expect(crumbs).toContainText("deeper");
  await expect(main(page).getByText("This folder is empty.")).toBeVisible();

  await page.keyboard.press("Alt+ArrowLeft");
  await expect(crumbs).not.toContainText("deeper");
  await expect(row(page, "deeper")).toBeFocused();
  await main(page).getByRole("button", { name: "Forward" }).click();
  await expect(crumbs).toContainText("deeper");
  await page.keyboard.press("Alt+ArrowUp");
  await expect(crumbs.getByText("alpha", { exact: true })).toBeVisible();
  await expect(crumbs).not.toContainText("deeper");

  await main(page)
    .getByRole("button", { name: "Bookmark this folder" })
    .click();
  await expect(
    main(page).getByRole("button", { name: "Remove bookmark" }),
  ).toBeVisible();
  await main(page).getByRole("button", { name: "Up to parent folder" }).click();
  await main(page)
    .getByRole("button", { name: "Bookmarks and recent folders" })
    .click();
  const menu = page.getByRole("menu");
  await expect(menu).toContainText("Bookmarks");
  await snapCurrent(page, "places-menu");
  await menu
    .getByRole("menuitem", { name: new RegExp(`${work}/alpha$`) })
    .first()
    .click();
  await expect(crumbs.getByText("alpha", { exact: true })).toBeVisible();
});

test("files: columns resize from the keyboard and the status bar adds up", async ({
  page,
  connectLive,
}) => {
  await connectLive("sftp");
  await seed(page, uniqueName("cols"));
  const handle = main(page).getByRole("separator", {
    name: "Resize Name column",
  });
  const before = Number(await handle.getAttribute("aria-valuenow"));
  await handle.focus();
  await page.keyboard.press("Shift+ArrowRight");
  await expect(handle).toHaveAttribute("aria-valuenow", String(before + 40));

  // a.txt (5 B) + b.bin (2 KiB) + c.json (2 B) + the link.
  await expect(main(page).getByText(/· 2\.0 KiB/)).toBeVisible();
  await main(page)
    .getByRole("checkbox", { name: "Select b.bin", exact: true })
    .click();
  await expect(main(page).getByText("1 selected (2.0 KiB)")).toBeVisible();
});

test("files: rename checks the name and properties change mode and group", async ({
  page,
  connectLive,
}) => {
  await connectLive("sftp");
  const dir = await seed(page, uniqueName("props"));
  const gid = sh("id -g tester");

  await row(page, "a.txt").focus();
  await page.keyboard.press("F2");
  const rename = page.getByRole("dialog", { name: "Rename" });
  const name = rename.getByRole("textbox");
  await expect(name).toHaveValue("a.txt");
  expect(
    await name.evaluate((el: HTMLInputElement) => [
      el.selectionStart,
      el.selectionEnd,
    ]),
  ).toEqual([0, 1]);
  await name.fill("b.bin");
  await expect(rename).toContainText("already exists here");
  await expect(rename.getByRole("button", { name: "Rename" })).toBeDisabled();
  await name.fill("a/b");
  await expect(rename).toContainText("cannot contain");
  await rename.getByRole("button", { name: "Cancel" }).click();

  await row(page, "a.txt").focus();
  await page.keyboard.press("Alt+Enter");
  const props = page.getByRole("dialog", { name: "a.txt properties" });
  await expect(props).toContainText("Text");
  await props.getByRole("checkbox", { name: "Owner execute" }).click();
  await expect(props).toContainText("0744");
  await props.getByPlaceholder("name or id").nth(1).fill(gid);
  await snapCurrent(page, "properties");
  await props.getByRole("button", { name: "Apply" }).click();
  const access = page.getByRole("dialog", { name: "Change access" });
  await expect(access).toBeVisible();
  await expect(props).toBeHidden();
  await snapCurrent(page, "access-confirm");
  await page.keyboard.press("Escape");
  await expect(access).toBeHidden();
  await expect(props).toContainText("0744");
  await expect(props.getByPlaceholder("name or id").nth(1)).toHaveValue(gid);
  await props.getByRole("button", { name: "Apply" }).click();
  await confirmAccess(page, "a.txt");
  await expect(props).toBeHidden();
  await expect(row(page, "a.txt")).toBeFocused();
  await expect
    .poll(() => sh(`stat -c '%a %g' ${dir}/a.txt`))
    .toBe(`744 ${gid}`);
});

test("files: F7 opens a second pane and a selection copies across", async ({
  page,
  connectLive,
}) => {
  await connectLive("sftp");
  const dir = await seed(page, uniqueName("dual"));
  await row(page, "a.txt").focus();
  await page.keyboard.press("F7");
  const left = main(page).getByRole("region", { name: "Left pane" });
  const right = main(page).getByRole("region", { name: "Right pane" });
  await expect(right).toBeVisible();

  await right.getByRole("row", { name: "data", exact: true }).click();
  await right
    .getByRole("row", { name: dir.split("/").pop()!, exact: true })
    .click();
  await right.getByRole("row", { name: "beta", exact: true }).click();
  await left
    .getByRole("checkbox", { name: "Select a.txt", exact: true })
    .click();
  await snap(page, "dual-pane");
  await selectionAction(page, "Copy to other pane", left);
  await expect(
    right.getByRole("row", { name: "a.txt", exact: true }),
  ).toBeVisible();
  expect(sh(`cat ${dir}/beta/a.txt`)).toBe("hello");

  // F6 hops between the panes without tabbing through the other toolbar.
  await row(page, "b.bin").first().focus();
  await page.keyboard.press("F6");
  await expect(right.locator(":focus")).toHaveCount(1);
  await page.keyboard.press("F6");
  await expect(left.locator(":focus")).toHaveCount(1);

  await page.keyboard.press("F7");
  await expect(right).toBeHidden();
});

for (const width of [1024, 1280, 1440]) {
  test(`files: a half pane at ${width}px keeps the selection bar on one row and Size in view`, async ({
    page,
    connectLive,
  }) => {
    // The harness connects through the full sidebar, which 1024 folds away.
    await connectLive("sftp");
    await seed(page, uniqueName(`half${width}`));
    await page.setViewportSize({ width, height: 800 });
    await row(page, "a.txt").focus();
    await page.keyboard.press("F7");
    const left = main(page).getByRole("region", { name: "Left pane" });
    await expect(
      main(page).getByRole("region", { name: "Right pane" }),
    ).toBeVisible();
    await left
      .getByRole("checkbox", { name: "Select a.txt", exact: true })
      .click();
    await left
      .getByRole("checkbox", { name: "Select b.bin", exact: true })
      .click();

    const bar = left.getByRole("region", { name: "Selection actions" });
    await expect(bar.getByRole("button", { name: /Delete/ })).toBeVisible();
    await expect(bar.getByRole("button", { name: /Clear/ })).toBeVisible();
    expect((await bar.boundingBox())!.height).toBeLessThan(60);

    const grid = left.getByRole("grid", { name: "Files" });
    const size = left.getByRole("columnheader", { name: /Sort by size/ });
    const gridBox = (await grid.boundingBox())!;
    const sizeBox = (await size.boundingBox())!;
    expect(sizeBox.x + sizeBox.width).toBeLessThanOrEqual(
      gridBox.x + gridBox.width + 1,
    );
    await snap(page, `dual-selection-${width}`);

    await selectionAction(page, "Permissions", left);
    await expect(
      page.getByRole("dialog", { name: /permissions/i }),
    ).toBeVisible();
    await snapCurrent(page, `dual-chmod-${width}`);
    await page.keyboard.press("Escape");
  });
}

test("files: dragging a row onto a folder moves it there", async ({
  page,
  connectLive,
}) => {
  await connectLive("sftp");
  const dir = await seed(page, uniqueName("drag"));
  // One DataTransfer carries the drag from start to drop, as in a real drag.
  const data = await page.evaluateHandle(() => new DataTransfer());
  await row(page, "c.json").dispatchEvent("dragstart", { dataTransfer: data });
  for (const type of ["dragenter", "dragover", "drop"])
    await row(page, "beta").dispatchEvent(type, { dataTransfer: data });
  await expect(page.getByText(/^Moved .* to .*beta\.$/).last()).toBeVisible();
  await expect(row(page, "c.json")).toHaveCount(0);
  expect(sh(`ls ${dir}/beta`)).toContain("c.json");
});
