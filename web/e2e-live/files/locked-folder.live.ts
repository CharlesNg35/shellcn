import { docker, targetContainer } from "../docker";
import { uniqueName } from "../fixtures";
import type { LiveProtocol } from "../connections";
import { expect, main, test } from "../smoke";
import { keepPreviewOpen, openFolder } from "./browser";

test.beforeEach(({ page }) => keepPreviewOpen(page));

function sh(service: string, script: string): string {
  return docker("exec", targetContainer(service), "sh", "-c", script).trim();
}

// A file the user may write, in a folder the user may not create files in.
const targets: Partial<
  Record<LiveProtocol, { service: string; root: string; start?: string }>
> = {
  ftp: { service: "ftp", root: "/ftp/tester" },
  sftp: { service: "sftp", root: "/home/tester/data", start: "data" },
};

for (const [protocol, { service, root, start }] of Object.entries(targets)) {
  test(`${protocol}: saving a writable file in a folder that refuses new files writes it in place`, async ({
    page,
    connectLive,
  }) => {
    const work = uniqueName("locked");
    const dir = `${root}/${work}`;
    sh(
      service,
      `mkdir -p '${dir}' && echo old > '${dir}/app.conf' && chown tester '${dir}/app.conf' && chmod 0640 '${dir}/app.conf' && chown root '${dir}' && chmod 0555 '${dir}'`,
    );
    const before = sh(service, `stat -c '%U %a %i' '${dir}/app.conf'`);
    await connectLive(protocol as LiveProtocol);
    if (start) await openFolder(page, start);
    await openFolder(page, work);
    await main(page)
      .getByRole("row", { name: "app.conf", exact: true })
      .click();
    const editor = main(page).locator(".cm-content").last();
    await expect(editor).toContainText("old");
    await editor.click();
    await page.keyboard.press("ControlOrMeta+a");
    await page.keyboard.insertText("new\n");
    await main(page).getByRole("button", { name: "Save", exact: true }).click();
    await expect(page.getByText(/saved/i).last()).toBeVisible();

    expect(sh(service, `cat '${dir}/app.conf'`)).toBe("new");
    expect(sh(service, `stat -c '%U %a %i' '${dir}/app.conf'`)).toBe(before);
    expect(sh(service, `ls -a '${dir}' | grep -c shellcn || true`)).toBe("0");
  });
}
