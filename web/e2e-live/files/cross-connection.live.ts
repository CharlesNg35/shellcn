import type { Page } from "@playwright/test";
import { docker, targetContainer } from "../docker";
import { openConnection, uniqueName } from "../fixtures";
import { snap, snapOverlay } from "../snap";
import { expect, main, test } from "../smoke";
import { openFolder, selectionAction } from "./browser";

function sh(script: string): string {
  return docker("exec", targetContainer("sftp"), "sh", "-c", script).trim();
}

function select(pane: ReturnType<typeof main>, name: string) {
  return pane.getByRole("checkbox", { name: `Select ${name}`, exact: true });
}

async function browse(page: Page, connection: string): Promise<void> {
  const right = main(page).getByRole("region", { name: "Right pane" });
  await right.getByRole("combobox", { name: "Browse" }).click();
  await page.getByRole("option", { name: connection }).first().click();
}

test("files: a selection copies to another connection and moves back, keeping both on a clash", async ({
  page,
  connectLive,
  issues,
}) => {
  // The clash is a real 409 the dialog then resolves.
  issues.allow(/status of 409 \(Conflict\)/);
  const sftp = await connectLive("sftp");
  const s3 = await connectLive("s3");
  await openConnection(page, sftp.name);
  const work = uniqueName("xconn");
  const dir = `/home/tester/data/${work}`;
  sh(
    `mkdir -p ${dir} && printf 'hello' > ${dir}/${work}.txt && chown -R tester ${dir}`,
  );
  await openFolder(page, "data");
  await openFolder(page, work);
  const name = `${work}.txt`;

  await main(page).getByRole("row", { name, exact: true }).focus();
  await page.keyboard.press("F7");
  const left = main(page).getByRole("region", { name: "Left pane" });
  const right = main(page).getByRole("region", { name: "Right pane" });
  await browse(page, s3.name);
  await expect(
    right.getByRole("row", { name: "README.txt", exact: true }),
  ).toBeVisible({
    timeout: 20_000,
  });

  await select(left, name).click();
  await selectionAction(page, "Copy to other pane", left);
  await expect(right.getByRole("row", { name, exact: true })).toBeVisible({
    timeout: 20_000,
  });
  await expect(
    page.getByText(`Copied ${name} to ${s3.name}.`).first(),
  ).toBeVisible();
  await snap(page, "cross-connection-copied");

  // Moving it back lands on the original: the user decides, and keeping both
  // writes a second copy and removes the object from the bucket.
  await select(right, name).click();
  await selectionAction(page, "Move to other pane", right);
  const conflict = page.getByRole("dialog", {
    name: "Replace existing files?",
  });
  await expect(conflict).toBeVisible({ timeout: 20_000 });
  await snapOverlay(page, "cross-connection-conflict");
  await conflict.getByRole("button", { name: "Keep both" }).click();
  await expect(
    left.getByRole("row", { name: `${work} (2).txt`, exact: true }),
  ).toBeVisible({
    timeout: 20_000,
  });
  await expect(right.getByRole("row", { name, exact: true })).toHaveCount(0);
  expect(sh(`cat '${dir}/${work} (2).txt'`)).toBe("hello");
  expect(sh(`cat ${dir}/${name}`)).toBe("hello");
});
