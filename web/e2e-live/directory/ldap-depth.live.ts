import type { Locator, Page } from "@playwright/test";
import { docker, targetContainer } from "../docker";
import {
  confirmTypedName,
  expandTree,
  expect,
  grid,
  main,
  openTreeItem,
  test,
} from "../smoke";
import { snapAtWidths, snapOverlay } from "../snap";

const base = "dc=live,dc=test";

// ldapsearch on the server itself: what the directory holds, not what the UI shows.
function onServer(filter: string, attrs: string[] = []): string {
  return docker(
    "exec",
    targetContainer("ldap"),
    "ldapsearch",
    "-x",
    "-LLL",
    "-H",
    "ldap://127.0.0.1",
    "-b",
    base,
    "-D",
    `cn=admin,${base}`,
    "-w",
    "ldap-pass",
    filter,
    ...attrs,
  );
}

// Binds as dn on the server: proof the password took.
function bindsAs(dn: string, password: string): string {
  return docker(
    "exec",
    targetContainer("ldap"),
    "ldapwhoami",
    "-x",
    "-H",
    "ldap://127.0.0.1",
    "-D",
    dn,
    "-w",
    password,
  );
}

async function runAction(page: Page, name: string): Promise<void> {
  const button = main(page).getByRole("button", { name, exact: true });
  if (await button.isVisible()) {
    await button.click();
    return;
  }
  await main(page)
    .getByRole("button", { name: "More actions" })
    .first()
    .click();
  await page.getByRole("menuitem", { name }).click();
}

async function openTab(page: Page, name: string): Promise<void> {
  await main(page).getByRole("tab", { name, exact: true }).click();
}

function treeItem(page: Page, name: string): Locator {
  return main(page).getByRole("treeitem", { name, exact: true }).first();
}

test("ldap depth: a 1200-user OU pages in natural order, and entries show schema facts", async ({
  page,
  connectLive,
}) => {
  await connectLive("ldap");
  await expandTree(page, ["Directory", "dc=live", "ou=people"]);
  const labels = main(page).getByRole("group").getByRole("treeitem");
  await expect(treeItem(page, "uid=user10")).toBeVisible({ timeout: 20_000 });
  const names = await labels.allInnerTexts();
  const order = (n: string) => names.findIndex((t) => t.trim().startsWith(n));
  expect(order("uid=user2")).toBeLessThan(order("uid=user10"));
  const more = main(page)
    .getByText(/Load more/)
    .first();
  await more.scrollIntoViewIfNeeded();
  await expect(more).toBeVisible();
  await more.click();
  await expect(treeItem(page, "uid=user350")).toBeAttached({ timeout: 20_000 });

  await openTreeItem(page, "uid=user1");
  await openTab(page, "Attributes");
  await expect(grid(page).locator("thead")).toContainText("Syntax");
  await expect(
    grid(page).locator("tbody tr").filter({ hasText: "objectClass" }).first(),
  ).toBeVisible();
  await snapAtWidths(page, "attributes");
  await openTab(page, "Member of");
  await expect(grid(page)).toContainText("cn=admins");
  await snapAtWidths(page, "member-of");
});

test("ldap depth: set a password, manage a group and delete a subtree, verified on the server", async ({
  page,
  connectLive,
}) => {
  await connectLive("ldap");
  await expandTree(page, ["Directory", "dc=live", "ou=people"]);
  await openTreeItem(page, "uid=user3");
  await runAction(page, "Set password");
  let dialog = page.getByRole("dialog");
  await dialog.getByLabel("New password").fill("Live-Secret-42");
  await snapOverlay(page, "set-password");
  await dialog.getByRole("button", { name: "Set password" }).click();
  await expect(dialog).toBeHidden({ timeout: 20_000 });
  expect(bindsAs(`uid=user3,ou=people,${base}`, "Live-Secret-42")).toContain(
    "dn:uid=user3",
  );

  await expandTree(page, ["ou=groups"]);
  await openTreeItem(page, "cn=admins");
  await openTab(page, "Members");
  await expect(grid(page)).toContainText("uid=user2");
  await runAction(page, "Add member");
  dialog = page.getByRole("dialog");
  await dialog.getByRole("combobox").fill("user7");
  await page
    .getByRole("option", { name: `uid=user7,ou=people,${base}`, exact: true })
    .click();
  await snapOverlay(page, "add-member");
  await dialog.getByRole("button", { name: "Add member" }).click();
  await expect(grid(page)).toContainText("uid=user7", { timeout: 20_000 });
  expect(onServer("(cn=admins)", ["member"])).toContain(
    `uid=user7,ou=people,${base}`,
  );
  await snapAtWidths(page, "members");

  await openTreeItem(page, "ou=services");
  await runAction(page, "Delete subtree");
  await snapOverlay(page, "delete-subtree-confirm");
  await confirmTypedName(page);
  await expect(
    page.getByText(/Deleted \d+ entr|succeeded/).first(),
  ).toBeVisible({ timeout: 20_000 });
  expect(onServer("(ou=services)", ["ou"])).not.toContain("ou: services");
});

test("ldap depth: the base entry shows the server and its encryption", async ({
  page,
  connectLive,
}) => {
  await connectLive("ldap");
  await expandTree(page, ["Directory"]);
  await openTreeItem(page, "dc=live");
  await openTab(page, "Server");
  await expect(
    main(page).getByText("Password Modify", { exact: false }).first(),
  ).toBeVisible({ timeout: 20_000 });
  await expect(
    main(page)
      .getByText(/plaintext/)
      .first(),
  ).toBeVisible();
  await snapAtWidths(page, "server");
  await openTab(page, "LDIF");
  await expect(main(page).getByText(`dn: ${base}`).first()).toBeVisible();
});

test("ldap depth: an LDIF import stops at the record the server refuses and says what was applied", async ({
  page,
  connectLive,
}) => {
  const people = `ou=people,${base}`;
  const ldif = [
    `dn: uid=user4,${people}`,
    "changetype: modify",
    "replace: description",
    "description: imported-live",
    "-",
    "",
    `dn: cn=nobody,${people}`,
    "changetype: delete",
    "",
    `dn: uid=user5,${people}`,
    "changetype: modify",
    "replace: description",
    "description: never",
    "-",
  ].join("\n");
  await connectLive("ldap");
  await expandTree(page, ["Directory"]);
  await openTreeItem(page, "dc=live");
  await runAction(page, "Import LDIF");
  await page.getByRole("dialog").getByLabel("Or paste LDIF").fill(ldif);
  await snapOverlay(page, "ldif-import");
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Import LDIF" })
    .click();
  await confirmTypedName(page);
  const toast = page.getByText("Import LDIF: 1 done, 2 skipped").first();
  await expect(toast).toBeVisible({ timeout: 20_000 });
  await page.getByRole("button", { name: "View details" }).first().click();
  const details = page.getByRole("dialog").last();
  await expect(details).toContainText(`cn=nobody,${people}`);
  await expect(details).toContainText("not applied: an earlier record failed");
  await snapOverlay(page, "ldif-import-result");
  expect(onServer("(uid=user4)", ["description"])).toContain(
    "description: imported-live",
  );
  expect(onServer("(uid=user5)", ["description"])).not.toContain(
    "description: never",
  );
});
