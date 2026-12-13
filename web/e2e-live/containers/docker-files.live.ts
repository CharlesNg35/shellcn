import { docker, targetContainer } from "../docker";
import { confirmTypedName, expect, main, openTreeItem, test } from "../smoke";
import { keepPreviewOpen, openFolder } from "../files/browser";

test.beforeEach(({ page }) => keepPreviewOpen(page));

// A container whose exec user is not root, with its config file in a folder
// that user may not create files in, as in many application images.
const name = "live-locked-app";

function engine(...args: string[]): string {
  return docker("exec", targetContainer("docker"), "docker", ...args).trim();
}

test.beforeAll(() => {
  engine("rm", "-f", name);
  engine(
    "run",
    "-d",
    "--name",
    name,
    "--user",
    "1000:1000",
    "alpine:3.20",
    "sleep",
    "2147483647",
  );
  engine(
    "exec",
    "-u",
    "0",
    name,
    "sh",
    "-c",
    "mkdir -p /srv/app && echo old > /srv/app/app.conf && chown 1000:1000 /srv/app/app.conf && chmod 0640 /srv/app/app.conf && chmod 0555 /srv/app",
  );
});

test.afterAll(() => {
  engine("rm", "-f", name);
});

test("docker: saving a writable file in a folder the exec user cannot write keeps owner, mode and inode", async ({
  page,
  connectLive,
}) => {
  const before = engine(
    "exec",
    name,
    "stat",
    "-c",
    "%u:%g %a %i",
    "/srv/app/app.conf",
  );
  await connectLive("docker");
  await openTreeItem(page, "Containers");
  await main(page).getByRole("row").filter({ hasText: name }).first().click();
  await main(page).getByRole("tab", { name: "Files" }).click();
  await openFolder(page, "srv");
  await openFolder(page, "app");
  await main(page).getByRole("row", { name: "app.conf", exact: true }).click();
  const editor = main(page).locator(".cm-content").last();
  await expect(editor).toContainText("old");
  await editor.click();
  await page.keyboard.press("ControlOrMeta+a");
  await page.keyboard.insertText("new\n");
  await main(page).getByRole("button", { name: "Save", exact: true }).click();
  await confirmTypedName(page);
  await expect
    .poll(() => engine("exec", name, "cat", "/srv/app/app.conf"), {
      timeout: 20_000,
    })
    .toBe("new");
  expect(
    engine("exec", name, "stat", "-c", "%u:%g %a %i", "/srv/app/app.conf"),
  ).toBe(before);
  expect(
    engine(
      "exec",
      name,
      "sh",
      "-c",
      "ls -a /srv/app /tmp | grep -c shellcn || true",
    ),
  ).toBe("0");
});
