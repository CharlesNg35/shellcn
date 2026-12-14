import { uniqueName } from "../fixtures";
import type { LiveProtocol } from "../connections";
import { expect, main, test } from "../smoke";
import {
  keepPreviewOpen,
  newFolder,
  openFolder,
  selectionAction,
  setSelected,
  uploadText,
  zipEntries,
  zipText,
} from "./browser";

test.beforeEach(({ page }) => keepPreviewOpen(page));

// Where each target lets the test user write.
const backends: Partial<Record<LiveProtocol, string | null>> = {
  sftp: "data",
  ftp: null,
  smb: null,
  webdav: null,
  s3: null,
};

for (const [protocol, start] of Object.entries(backends)) {
  test(`${protocol}: uploads ask before replacing, copies stay out of themselves, folders delete only with consent`, async ({
    page,
    connectLive,
    issues,
  }) => {
    // The refused copy and the upload conflict are real 400/409 responses.
    issues.allow(/status of (400 \(Bad Request\)|409 \(Conflict\))/);
    const work = uniqueName("safety");
    await connectLive(protocol as LiveProtocol);
    if (start) await openFolder(page, start);
    await newFolder(page, work);
    await openFolder(page, work);

    await uploadText(page, "notes.txt", "first");
    await expect(
      main(page).getByRole("row", { name: "notes.txt", exact: true }),
    ).toBeVisible();
    await uploadText(page, "notes.txt", "second");
    const replace = page.getByRole("dialog", {
      name: /^Replace existing (files?|folders?|items?)\?$/,
    });
    await expect(replace).toContainText("notes.txt already exists");
    await replace.getByRole("button", { name: "Replace" }).click();
    await expect(page.getByText("Uploaded 1 file.").last()).toBeVisible();

    await newFolder(page, "box");
    await openFolder(page, "box");
    await uploadText(page, "inner.txt", "inner");
    await expect(
      main(page).getByRole("row", { name: "inner.txt", exact: true }),
    ).toBeVisible();
    await main(page)
      .getByRole("navigation")
      .getByText(work, { exact: true })
      .click();

    await setSelected(page, "box", true);
    await selectionAction(page, "Copy");
    const copy = page.getByRole("dialog", { name: /^Copy 1 item/ });
    const destination = copy.getByRole("textbox", {
      name: "Operation destination",
    });
    await destination.fill(`${await destination.inputValue()}/box`);
    await copy.getByRole("button", { name: "Copy", exact: true }).click();
    await expect(copy).toContainText("into itself");
    await copy.getByRole("button", { name: "Cancel" }).click();

    await setSelected(page, "box", false);
    await setSelected(page, "notes.txt", true);
    await selectionAction(page, "Copy");
    await destination.fill(`${await destination.inputValue()}/box`);
    await copy.getByRole("button", { name: "Copy", exact: true }).click();
    await expect(copy).toContainText("Copy complete");
    await copy.getByRole("button", { name: "Cancel" }).click();
    await expect(copy).toBeHidden();
    await setSelected(page, "notes.txt", false);
    await setSelected(page, "box", true);

    const archive = page.waitForEvent("download");
    await selectionAction(page, "Download zip");
    const download = await archive;
    expect(download.suggestedFilename()).toBe("box.zip");
    const saved = test.info().outputPath(`${protocol}-box.zip`);
    await download.saveAs(saved);
    expect(zipEntries(saved).filter((e) => !e.endsWith("/"))).toEqual([
      "box/inner.txt",
      "box/notes.txt",
    ]);
    expect(zipText(saved, "box/notes.txt")).toBe("second");

    await selectionAction(page, "Delete");
    const confirm = page.getByRole("dialog", { name: "Delete selection" });
    await expect(confirm).toContainText(
      "The selected folder is deleted with everything inside it.",
    );
    await confirm.getByRole("button", { name: "Delete" }).click();
    if (protocol === "smb") {
      // Samba shows links as folders, so only empty folders delete there.
      await expect(page.getByText(/Empty it first/).last()).toBeVisible();
      await expect(
        main(page).getByRole("row", { name: "box", exact: true }),
      ).toBeVisible();
      return;
    }
    await expect(
      main(page).getByRole("row", { name: "box", exact: true }),
    ).toHaveCount(0);
    await expect(
      main(page).getByRole("row", { name: "notes.txt", exact: true }),
    ).toBeVisible();
  });
}
