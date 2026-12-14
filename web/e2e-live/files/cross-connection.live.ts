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
    name: /^Replace existing (files?|folders?|items?)\?$/,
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

test("files: folders move between connections whole, and the original goes only once copied", async ({
  page,
  connectLive,
}) => {
  const sftp = await connectLive("sftp");
  const ftp = await connectLive("ftp");
  const s3 = await connectLive("s3");
  await openConnection(page, sftp.name);
  const work = uniqueName("xmove");
  const dir = `/home/tester/data/${work}`;
  const [one, two] = [`${work}-one`, `${work}-two`];
  sh(
    `mkdir -p ${dir}/${one}/sub ${dir}/${two}/sub && printf 'a' > ${dir}/${one}/a.txt && printf 'bb' > ${dir}/${one}/sub/b.txt && printf 'c' > ${dir}/${two}/c.txt && printf 'dd' > ${dir}/${two}/sub/d.txt && chown -R tester ${dir}`,
  );
  await openFolder(page, "data");
  await openFolder(page, work);
  await main(page).getByRole("row", { name: one, exact: true }).focus();
  await page.keyboard.press("F7");
  const left = main(page).getByRole("region", { name: "Left pane" });
  const right = main(page).getByRole("region", { name: "Right pane" });

  // SFTP to FTP: the folder lands whole and leaves the SFTP side.
  await browse(page, ftp.name);
  await expect(
    right.getByRole("row", { name: "README.txt", exact: true }),
  ).toBeVisible({ timeout: 20_000 });
  await select(left, one).click();
  await selectionAction(page, "Move to other pane", left);
  await expect(right.getByRole("row", { name: one, exact: true })).toBeVisible({
    timeout: 30_000,
  });
  await expect(left.getByRole("row", { name: one, exact: true })).toHaveCount(
    0,
  );
  expect(sh(`test -e ${dir}/${one} && echo left || echo gone`)).toBe("gone");
  await right.getByRole("row", { name: one, exact: true }).dblclick();
  await expect(
    right.getByRole("row", { name: "a.txt", exact: true }),
  ).toBeVisible();
  await expect(
    right.getByRole("row", { name: "sub", exact: true }),
  ).toBeVisible();
  await snap(page, "cross-connection-folder-moved");

  // SFTP to S3 and back: the tree survives both moves byte for byte.
  await browse(page, s3.name);
  await expect(
    right.getByRole("row", { name: "README.txt", exact: true }),
  ).toBeVisible({ timeout: 20_000 });
  await select(left, two).click();
  await selectionAction(page, "Move to other pane", left);
  await expect(right.getByRole("row", { name: two, exact: true })).toBeVisible({
    timeout: 30_000,
  });
  expect(sh(`test -e ${dir}/${two} && echo left || echo gone`)).toBe("gone");
  await select(right, two).click();
  await selectionAction(page, "Move to other pane", right);
  await expect(left.getByRole("row", { name: two, exact: true })).toBeVisible({
    timeout: 30_000,
  });
  await expect(right.getByRole("row", { name: two, exact: true })).toHaveCount(
    0,
  );
  expect(sh(`cat ${dir}/${two}/c.txt ${dir}/${two}/sub/d.txt`)).toBe("cdd");
});
