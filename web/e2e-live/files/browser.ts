import { execFileSync } from "node:child_process";
import type { Locator, Page } from "@playwright/test";
import { expect, main } from "../smoke";

export async function openFolder(page: Page, name: string): Promise<void> {
  await main(page).getByRole("row", { name, exact: true }).click();
  await expect(
    main(page).getByRole("navigation").getByText(name, { exact: true }),
  ).toBeVisible();
}

export async function newFolder(page: Page, name: string): Promise<void> {
  await main(page).getByRole("button", { name: "New folder" }).click();
  const dialog = page.getByRole("dialog", { name: "New Folder" });
  await dialog.getByRole("textbox").fill(name);
  await dialog.getByRole("button", { name: "Create" }).click();
  await expect(dialog).toBeHidden();
  await expect(
    main(page).getByRole("row", { name, exact: true }),
  ).toBeVisible();
}

export async function uploadText(
  page: Page,
  name: string,
  body: string,
): Promise<void> {
  await main(page)
    .locator('input[type="file"]')
    .setInputFiles({ name, mimeType: "text/plain", buffer: Buffer.from(body) });
}

export async function setSelected(
  page: Page,
  name: string,
  checked: boolean,
): Promise<void> {
  await main(page)
    .getByRole("checkbox", { name: `Select ${name}`, exact: true })
    .setChecked(checked);
}

// A narrow selection bar folds all but Delete and Clear into "More".
export async function selectionAction(
  page: Page,
  label: string,
  scope: Locator = main(page),
): Promise<void> {
  const bar = scope.getByRole("region", { name: "Selection actions" });
  const more = bar.getByRole("button", { name: "More selection actions" });
  if (await more.isVisible()) {
    await more.click();
    await page.getByRole("menuitem", { name: label, exact: true }).click();
    return;
  }
  await bar.getByRole("button", { name: label, exact: true }).click();
}

// Types the name (or the item count) a permissions or ownership change asks
// for, then applies it.
export async function confirmAccess(page: Page, phrase: string): Promise<void> {
  const dialog = page.getByRole("dialog", { name: "Change access" });
  await dialog.getByRole("textbox").fill(phrase);
  await dialog.getByRole("button", { name: "Apply" }).click();
  await expect(dialog).toBeHidden();
}

function python(script: string, ...args: string[]): string {
  return execFileSync("python3", ["-I", "-c", script, ...args]).toString();
}

// Fails on a corrupt archive, so a truncated download cannot pass as a zip.
export function zipEntries(file: string): string[] {
  return python(
    "import sys, zipfile; z = zipfile.ZipFile(sys.argv[1]); assert z.testzip() is None; print('\\n'.join(z.namelist()))",
    file,
  )
    .trim()
    .split("\n")
    .sort();
}

export function zipText(file: string, entry: string): string {
  return python(
    "import sys, zipfile; sys.stdout.write(zipfile.ZipFile(sys.argv[1]).read(sys.argv[2]).decode())",
    file,
    entry,
  );
}

// The preview pane starts closed; specs about previewing turn it on the way
// a user would leave it, once, before the app loads.
export async function keepPreviewOpen(page: Page): Promise<void> {
  await page.addInitScript(() => {
    if (localStorage.getItem("shellcn.files.preview") === null)
      localStorage.setItem("shellcn.files.preview", "true");
  });
}
