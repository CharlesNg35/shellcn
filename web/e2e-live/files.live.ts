import type { Page } from "@playwright/test";
import { live } from "./env";
import {
  createConnection,
  expect,
  openConnection,
  test,
  uniqueName,
} from "./fixtures";
import { sha256, targetExec } from "./targets";

const sftp = uniqueName("live-sftp");
const root = "/config/live-files";

async function openFolder(page: Page, name: string): Promise<void> {
  await page.getByRole("button", { name: `Open ${name}`, exact: true }).click();
  await expect(page.getByRole("navigation").getByText(name)).toBeVisible();
}

async function openSftpAt(page: Page, folder: string): Promise<void> {
  await openConnection(page, sftp);
  await openFolder(page, folder);
}

test.beforeAll(async ({ browser }) => {
  targetExec(
    "ssh",
    `rm -rf ${root} && mkdir -p ${root} && cd ${root} && { printf x; yes é | head -n 1000000 | tr -d '\\n'; } > big.log && printf 'hello\\n' > small.txt && chown -R 1000:1000 ${root}`,
  );
  const page = await browser.newPage();
  const { ssh } = live.targets;
  await createConnection(page, "SFTP", sftp, {
    host: ssh.host,
    port: ssh.port,
    user: ssh.user,
    host_key_verification: { select: "Do not verify (unsafe)" },
    password: ssh.password,
  });
  await page.close();
});

test("a truncated text preview is read-only and never saved back", async ({
  page,
}) => {
  const before = sha256("ssh", `${root}/big.log`);
  await openSftpAt(page, "live-files");
  await page.getByRole("button", { name: "Select big.log" }).click();

  await expect(page.getByText(/too large to edit inline/)).toBeVisible();
  await expect(page.getByText(/Showing the first 1024\.0 KB of 1\.9 MB/)).toBeVisible();
  await expect(page.getByRole("button", { name: "Save" })).toHaveCount(0);
  await expect(
    page.getByRole("link", { name: "Download full file" }),
  ).toBeVisible();
  expect(sha256("ssh", `${root}/big.log`)).toBe(before);
});

test("a small text file still edits and saves in place", async ({ page }) => {
  await openSftpAt(page, "live-files");
  await page.getByRole("button", { name: "Select small.txt" }).click();
  const editor = page.locator(".cm-content").first();
  await editor.click();
  await page.keyboard.press("Control+Home");
  await page.keyboard.press("End");
  await page.keyboard.type(" edited");
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page.getByText("Saved.")).toBeVisible();
  expect(targetExec("ssh", `cat ${root}/small.txt`)).toContain("hello edited");
});
