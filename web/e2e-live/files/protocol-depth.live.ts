import { execFileSync } from "node:child_process";
import type { Page } from "@playwright/test";
import { live } from "../env";
import type { LiveProtocol } from "../connections";
import { uniqueName } from "../fixtures";
import { snapCurrent, snapOverlay } from "../snap";
import { expect, main, test } from "../smoke";
import { newFolder, openFolder, uploadText } from "./browser";

// Where each target lets the test user write, and a fact its details must
// show.
// exclusive: the protocol creates a kept copy exclusively, so the conflict
// prompt carries no best-effort note.
const targets: Record<
  string,
  { start: string | null; fact: RegExp; exclusive: boolean }
> = {
  sftp: {
    start: "data",
    fact: /Owner\s*\d+|Owner\s*\w+ \(\d+\)/,
    exclusive: true,
  },
  ftp: { start: null, fact: /Encryption\s*None/, exclusive: false },
  ftps: { start: null, fact: /TLS\s*Version\s*TLS 1\.[23]/, exclusive: false },
  smb: { start: null, fact: /Attributes\s*Archive|Created/, exclusive: true },
  s3: { start: null, fact: /Storage class\s*STANDARD/, exclusive: true },
  webdav: { start: null, fact: /ETag/, exclusive: false },
};

async function openProperties(page: Page, name: string): Promise<void> {
  await main(page).getByRole("row", { name, exact: true }).click({
    button: "right",
  });
  await page.getByRole("menuitem", { name: /Properties/ }).click();
}

for (const [protocol, { start, fact, exclusive }] of Object.entries(targets)) {
  test(`${protocol}: properties show the protocol's own facts, and a conflicting upload can keep both`, async ({
    page,
    connectLive,
    issues,
  }) => {
    // The second upload is refused as a conflict on purpose.
    issues.allow(/status of 409 \(Conflict\)/);
    await connectLive(protocol as LiveProtocol);
    if (start) await openFolder(page, start);
    const work = uniqueName("depth");
    await newFolder(page, work);
    await openFolder(page, work);
    await uploadText(page, "report.txt", "first");
    await expect(
      main(page).getByRole("row", { name: "report.txt", exact: true }),
    ).toBeVisible();

    await openProperties(page, "report.txt");
    const dialog = page.getByRole("dialog", { name: "report.txt properties" });
    const details = dialog.locator('[data-test="file-details"]');
    await expect(details).toHaveAttribute("aria-busy", "false");
    await expect(details).toContainText(fact);
    await snapOverlay(page, "properties");
    await page.keyboard.press("Escape");
    await expect(dialog).toBeHidden();

    await uploadText(page, "report.txt", "second");
    const conflict = page.getByRole("dialog", {
      name: /^Replace existing (files?|folders?|items?)\?$/,
    });
    await expect(conflict).toContainText("keep both");
    await expect(
      conflict.locator('[data-test="keep-both-best-effort"]'),
    ).toHaveCount(exclusive ? 0 : 1);
    await snapOverlay(page, "conflict");
    await conflict.getByRole("button", { name: "Keep both" }).click();
    await expect(
      main(page).getByRole("row", { name: "report (2).txt", exact: true }),
    ).toBeVisible();
    await expect(
      main(page).getByRole("row", { name: "report.txt", exact: true }),
    ).toBeVisible();
  });
}

test("s3: a share link downloads the object without signing in", async ({
  page,
  connectLive,
}) => {
  await connectLive("s3");
  const work = uniqueName("link");
  await newFolder(page, work);
  await openFolder(page, work);
  await uploadText(page, "shared.txt", "hello from a link");
  await main(page)
    .getByRole("row", { name: "shared.txt", exact: true })
    .click({ button: "right" });
  await page.getByRole("menuitem", { name: /Share link/ }).click();
  const dialog = page.getByRole("dialog", { name: "Share shared.txt" });
  await dialog.getByRole("button", { name: "Create link" }).click();
  const link = dialog.getByRole("textbox", { name: "Link" });
  await expect(link).toHaveValue(/X-Amz-Expires=3600/);
  await snapOverlay(page, "share-link");
  const res = await page.request
    .get(await link.inputValue(), { timeout: 10_000 })
    .catch(() => null);
  test.skip(
    !res,
    "the object store's address is not reachable from the test runner",
  );
  expect(res!.status()).toBe(200);
  expect(await res!.text()).toBe("hello from a link");
});

// Keep both is exclusive on S3 only if the server refuses a PUT with
// If-None-Match: * over an existing object. Ask the live target directly.
test("the s3 target refuses a conditional create over an existing object", () => {
  const s3 = live.targets.s3;
  const url = `${s3.endpoint}/${s3.bucket}/${uniqueName("cond")}.txt`;
  const put = () =>
    curlStatus([
      "--aws-sigv4",
      "aws:amz:us-east-1:s3",
      "--user",
      `${s3.accessKey}:${s3.secretKey}`,
      "-H",
      "If-None-Match: *",
      "-X",
      "PUT",
      "--data-binary",
      "x",
      url,
    ]);
  expect(put()).toBe(200);
  expect(put()).toBe(412);
});

function curlStatus(args: string[]): number {
  const out = execFileSync(
    "curl",
    ["-s", "-o", "/dev/null", "-w", "%{http_code}", ...args],
    { encoding: "utf8" },
  );
  return Number(out.trim());
}

test("s3: Ctrl+L on the Files tab edits the path of the panel it shows", async ({
  page,
  connectLive,
}) => {
  await connectLive("s3");
  const tab = main(page).getByRole("tab", { name: "Files" });
  await tab.focus();
  await page.keyboard.press("ControlOrMeta+l");
  const path = main(page).getByRole("textbox", { name: "Folder path" });
  await expect(path).toBeFocused();
  await snapCurrent(page, "location-from-tab");
  await page.keyboard.press("Escape");
  await expect(path).toBeHidden();
});
