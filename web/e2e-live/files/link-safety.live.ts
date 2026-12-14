import { docker, targetContainer } from "../docker";
import { uniqueName } from "../fixtures";
import type { LiveProtocol } from "../connections";
import { expect, main, test } from "../smoke";
import {
  keepPreviewOpen,
  openFolder,
  selectionAction,
  setSelected,
  uploadText,
} from "./browser";

test.beforeEach(({ page }) => keepPreviewOpen(page));

function sh(service: string, script: string): string {
  return docker("exec", targetContainer(service), "sh", "-c", script).trim();
}

// Where each server keeps what the test user sees at the start of the browser.
const roots: Partial<Record<LiveProtocol, { service: string; dir: string }>> = {
  smb: { service: "smb", dir: "/storage" },
  ftp: { service: "ftp", dir: "/ftp/tester" },
};

for (const [protocol, { service, dir }] of Object.entries(roots)) {
  test(`${protocol}: deleting a linked folder never empties the folder it points to`, async ({
    page,
    connectLive,
    issues,
  }) => {
    issues.allow(/status of 409 \(Conflict\)/);
    const work = uniqueName("links");
    const base = `${dir}/${work}`;
    sh(
      service,
      `mkdir -p '${base}/target' && echo keep > '${base}/target/keep.txt' && ln -s target '${base}/link' && chown -R $(stat -c %u:%g '${dir}') '${base}' && chown -h $(stat -c %u:%g '${dir}') '${base}/link'`,
    );
    await connectLive(protocol as LiveProtocol);
    await openFolder(page, work);
    await setSelected(page, "link", true);
    await selectionAction(page, "Delete");
    await page
      .getByRole("dialog", { name: "Delete selection" })
      .getByRole("button", { name: "Delete" })
      .click();
    if (protocol === "smb") {
      await expect(page.getByText(/Empty it first/).last()).toBeVisible();
    } else {
      await expect(page.getByText("Deleted.").last()).toBeVisible();
    }
    expect(sh(service, `cat '${base}/target/keep.txt'`)).toBe("keep");
  });
}

test("sftp: replacing a file that is a link replaces the link, not its target", async ({
  page,
  connectLive,
  issues,
}) => {
  // The first upload attempt is the real 409 that asks before replacing.
  issues.allow(/status of 409 \(Conflict\)/);
  const work = uniqueName("replace-link");
  const base = `/home/tester/data/${work}`;
  sh(
    "sftp",
    `mkdir -p '${base}/dest' && echo secret > '${base}/secret.txt' && ln -s ../secret.txt '${base}/dest/foo' && chown -R tester '${base}' && chown -h tester '${base}/dest/foo'`,
  );
  await connectLive("sftp");
  await openFolder(page, "data");
  await openFolder(page, work);
  await openFolder(page, "dest");
  await uploadText(page, "foo", "replaced");
  await page
    .getByRole("dialog", {
      name: /^Replace existing (files?|folders?|items?)\?$/,
    })
    .getByRole("button", { name: "Replace" })
    .click();
  await expect(page.getByText("Uploaded 1 file.").last()).toBeVisible();
  expect(sh("sftp", `cat '${base}/secret.txt'`)).toBe("secret");
  expect(
    sh(
      "sftp",
      `[ -L '${base}/dest/foo' ] && echo link || cat '${base}/dest/foo'`,
    ),
  ).toBe("replaced");
  expect(sh("sftp", `ls -a '${base}/dest' | grep -c shellcn || true`)).toBe(
    "0",
  );
  await expect(
    main(page).getByRole("row", { name: "foo", exact: true }),
  ).toBeVisible();
});

test("sftp: replacing a file owned by someone else keeps its owner and mode", async ({
  page,
  connectLive,
  issues,
}) => {
  issues.allow(/status of 409 \(Conflict\)/);
  const work = uniqueName("owner");
  const base = `/home/tester/data/${work}`;
  sh(
    "sftp",
    `mkdir -p '${base}' && chown tester '${base}' && echo old > '${base}/app.conf' && chown root:root '${base}/app.conf' && chmod 0666 '${base}/app.conf'`,
  );
  await connectLive("sftp");
  await openFolder(page, "data");
  await openFolder(page, work);
  await uploadText(page, "app.conf", "new");
  await page
    .getByRole("dialog", {
      name: /^Replace existing (files?|folders?|items?)\?$/,
    })
    .getByRole("button", { name: "Replace" })
    .click();
  await expect(page.getByText("Uploaded 1 file.").last()).toBeVisible();
  expect(sh("sftp", `cat '${base}/app.conf'`)).toBe("new");
  expect(sh("sftp", `stat -c '%U:%G %a' '${base}/app.conf'`)).toBe(
    "root:root 666",
  );
  expect(sh("sftp", `ls -a '${base}' | grep -c shellcn || true`)).toBe("0");
});
