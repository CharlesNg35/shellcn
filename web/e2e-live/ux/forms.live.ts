import { execFileSync } from "node:child_process";
import { mkdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import type { Locator, Page } from "@playwright/test";
import { connectionSpecs } from "../connections";
import { live } from "../env";
import {
  createConnection,
  fieldControl,
  openConnection,
  uniqueName,
} from "../fixtures";
import { pluginManifest } from "../manifest";
import { expandTree, expect, main, openTreeItem, test } from "../smoke";

// Opt-in UX capture (not part of a CI profile): walks the form and action
// states a user meets and saves screenshots for review.
const dir = join(process.env.LIVE_ROOT ?? "..", "tmp", "screens", "forms");
mkdirSync(dir, { recursive: true });

const ssh = live.targets.ssh;
test.use({ video: "on" });

async function shot(page: Page, name: string): Promise<void> {
  await page.waitForTimeout(250);
  await page.screenshot({ path: join(dir, `${name}.png`) });
}

async function openSSHForm(page: Page): Promise<Locator> {
  await page.goto("/");
  await expect(page.getByRole("main")).toBeVisible();
  const navToggle = page.getByRole("button", { name: "Open navigation" });
  if (await navToggle.isVisible()) await navToggle.click();
  await page.getByRole("button", { name: "Add connection" }).click();
  const dialog = page.getByRole("dialog", { name: "Add connection" });
  await dialog.getByText("SSH", { exact: true }).first().click();
  return dialog;
}

async function fillSSH(dialog: Locator, name: string): Promise<void> {
  await dialog.locator("#conn-name").fill(name);
  await (await fieldControl(dialog, "host")).fill(ssh.host);
  await (await fieldControl(dialog, "port")).fill(String(ssh.port));
  await (await fieldControl(dialog, "user")).fill(ssh.user);
  await (await fieldControl(dialog, "password")).fill(ssh.password);
}

async function fetchKey(page: Page, dialog: Locator): Promise<Locator> {
  await dialog.getByRole("button", { name: "Fetch host key" }).click();
  const review = page.getByRole("dialog", { name: /Review host key/i });
  await expect(review).toBeVisible({ timeout: 20_000 });
  return review;
}

async function pasteInto(page: Page, control: Locator, text: string) {
  await control.fill("");
  await control.focus();
  await page.keyboard.insertText(text);
}

const otherKey =
  "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl";

for (const theme of ["light", "dark"] as const) {
  test(`ssh connection form states (${theme})`, async ({ page }) => {
    await page.addInitScript(
      (t) => localStorage.setItem("shellcn.theme", t),
      theme,
    );
    const dialog = await openSSHForm(page);
    await shot(page, `${theme}-01-ssh-empty`);

    await dialog.getByRole("button", { name: "Create connection" }).click();
    await shot(page, `${theme}-02-ssh-errors`);

    await fillSSH(dialog, uniqueName(`ux-${theme}`));
    await page.route("**/config/probe", async (route) => {
      await new Promise((r) => setTimeout(r, 1500));
      await route.continue();
    });
    await dialog.getByRole("button", { name: "Fetch host key" }).click();
    await shot(page, `${theme}-03-probe-loading`);
    const review = page.getByRole("dialog", { name: /Review host key/i });
    await expect(review).toBeVisible({ timeout: 20_000 });
    await shot(page, `${theme}-04-review-new`);
    await review.getByRole("button", { name: "Trust and pin" }).click();
    await shot(page, `${theme}-05-pinned`);
    await page.unroute("**/config/probe");

    const hostKey = await fieldControl(dialog, "host_key");
    const pinned = await hostKey.inputValue();
    await pasteInto(
      page,
      hostKey,
      `[${ssh.host}]:${ssh.port} ${pinned} comment@host`,
    );
    const same = await fetchKey(page, dialog);
    await expect(
      same.getByText(/matches the key already pinned/),
    ).toBeVisible();
    await shot(page, `${theme}-06-review-same`);
    await same.getByRole("button", { name: "Done" }).click();

    await pasteInto(page, hostKey, otherKey);
    const changed = await fetchKey(page, dialog);
    await expect(changed.getByText(/intercepting/)).toBeVisible();
    await shot(page, `${theme}-07-review-changed`);
    await changed.getByRole("button", { name: "Replace pinned key" }).click();

    await dialog.getByRole("button", { name: "Create connection" }).click();
    await expect(dialog).toBeHidden();
  });
}

test("ssh connection form on a narrow screen", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const dialog = await openSSHForm(page);
  await dialog.getByRole("button", { name: "Create connection" }).click();
  await shot(page, "narrow-01-ssh-errors");
  await fillSSH(dialog, uniqueName("ux-narrow"));
  await fetchKey(page, dialog);
  await shot(page, "narrow-02-review");
});

test("ssh connection form by keyboard only, with its accessible names", async ({
  page,
}) => {
  const dialog = await openSSHForm(page);
  writeFileSync(join(dir, "aria-ssh-dialog.txt"), await dialog.ariaSnapshot());
  await dialog.locator("#conn-name").focus();
  await page.keyboard.type(uniqueName("ux-kbd"));
  await page.keyboard.press("Tab");
  await expect(dialog.locator('[role="combobox"]:focus')).toHaveCount(1);
  await page.keyboard.press("Tab");
  await shot(page, "kbd-01-focus-after-tab");
  await page.keyboard.press("Enter");
  await shot(page, "kbd-02-enter-submits-and-focuses-first-error");
  await expect(await fieldControl(dialog, "host")).toBeFocused();
});

test("postgresql forms: nested columns and typed drop", async ({
  page,
  sqlTables,
}) => {
  const manifest = await pluginManifest(page.request, "postgresql");
  const name = uniqueName("ux-pg");
  await createConnection(page, manifest.title, name, {
    ...connectionSpecs.postgresql.fields(),
    read_only: { toggle: false },
  });
  const table = uniqueName("ux_parent").replace(/-/g, "_");
  sqlTables("postgres", table, `${table}_child`);
  execFileSync("docker", [
    "exec",
    `${live.composeProject}-postgres-1`,
    "psql",
    "-U",
    live.targets.postgres.user,
    "-d",
    live.targets.postgres.database,
    "-c",
    `CREATE TABLE ${table} (id int PRIMARY KEY, label text);
     INSERT INTO ${table} VALUES (1, 'referenced'), (2, 'free'), (3, 'free too');
     CREATE TABLE ${table}_child (id int PRIMARY KEY, parent int REFERENCES ${table}(id));
     INSERT INTO ${table}_child VALUES (1, 1);`,
  ]);

  await openConnection(page, name);
  await expect(
    main(page).getByRole("button", { name: "Disconnect" }),
  ).toBeVisible({ timeout: 30_000 });
  await expandTree(page, ["Databases", live.targets.postgres.database]);
  await openTreeItem(page, "public");
  await main(page).getByRole("tab", { name: "Tables" }).click();

  await main(page).getByRole("button", { name: "Create table" }).click();
  const form = page.getByRole("dialog", { name: /Create table/ });
  await (await fieldControl(form, "name")).fill("ux_tmp");
  await (await fieldControl(form, "columns[0].name")).fill("1bad");
  await form.getByRole("button", { name: "Create table", exact: true }).click();
  await shot(page, "pg-01-nested-errors");
  await form.getByRole("button", { name: "Cancel" }).click();
  const discard = page.getByRole("alertdialog");
  if (await discard.isVisible()) {
    await shot(page, "pg-02-discard-guard");
    await discard.getByRole("button", { name: "Discard changes" }).click();
  }

  const row = main(page)
    .getByRole("row")
    .filter({ hasText: `${table}_child` })
    .first();
  await expect(row).toBeVisible({ timeout: 20_000 });
  await row.click();
  await main(page).getByRole("button", { name: "Danger zone" }).first().click();
  await page.getByRole("menuitem", { name: "Drop table" }).click();
  const confirm = page
    .getByRole("dialog")
    .filter({ hasText: `${table}_child` })
    .last();
  await shot(page, "pg-03-typed-confirm-empty");
  await confirm.getByRole("textbox").last().pressSequentially(`${table}_chi`);
  await shot(page, "pg-04-typed-confirm-partial");
  await confirm.getByRole("textbox").last().pressSequentially("ld");
  await shot(page, "pg-05-typed-confirm-ready");
  await confirm.getByRole("button", { name: "Cancel" }).click();
  await expect(confirm).toBeHidden();
});
