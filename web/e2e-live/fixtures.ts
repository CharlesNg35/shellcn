import {
  test as base,
  expect,
  type Locator,
  type Page,
} from "@playwright/test";

const IGNORED_CONSOLE = [/Download the Vue Devtools/];

export interface BrowserIssues {
  errors: string[];
  allow: (pattern: RegExp) => void;
}

export const test = base.extend<{ issues: BrowserIssues }>({
  issues: [
    async ({ page }, use) => {
      const errors: string[] = [];
      const allowed: RegExp[] = [...IGNORED_CONSOLE];
      page.on("console", (msg) => {
        if (msg.type() === "error") errors.push(`console: ${msg.text()}`);
      });
      page.on("pageerror", (err) => errors.push(`pageerror: ${err.message}`));
      await use({ errors, allow: (pattern) => allowed.push(pattern) });
      const unexpected = errors.filter(
        (e) => !allowed.some((pattern) => pattern.test(e)),
      );
      expect(unexpected, "browser console errors").toEqual([]);
    },
    { auto: true },
  ],
});

export { expect };

export type FieldValue =
  | string
  | number
  | { select: string }
  | { toggle: boolean };

async function fieldControl(scope: Locator, key: string): Promise<Locator> {
  const byId = scope.locator(`#field-${key}`);
  if (await byId.count()) return byId;
  // Controls without an id (toggles) are reached through their labelled field.
  return scope
    .locator(`label[for="field-${key}"]`)
    .locator("xpath=..")
    .getByRole("switch");
}

async function fillField(
  page: Page,
  scope: Locator,
  key: string,
  value: FieldValue,
): Promise<void> {
  const control = await fieldControl(scope, key);
  if (typeof value !== "object") {
    await control.fill(String(value));
  } else if ("toggle" in value) {
    await control.setChecked(value.toggle);
  } else {
    await control.click();
    await page.getByRole("option", { name: value.select, exact: true }).click();
  }
}

export async function createConnection(
  page: Page,
  protocol: string,
  name: string,
  fields: Record<string, FieldValue>,
): Promise<void> {
  await page.goto("/");
  await page.getByRole("button", { name: "Add connection" }).click();
  const dialog = page.getByRole("dialog", { name: "Add connection" });
  await dialog.getByText(protocol, { exact: true }).first().click();
  await dialog.locator("#conn-name").fill(name);
  for (const [key, value] of Object.entries(fields)) {
    await fillField(page, dialog, key, value);
  }
  await dialog.getByRole("button", { name: "Create connection" }).click();
  await expect(dialog).toBeHidden();
}

export async function selectConnection(
  page: Page,
  name: string,
): Promise<void> {
  await page.goto("/");
  await page.getByRole("button", { name }).first().click();
}

export async function openConnection(page: Page, name: string): Promise<void> {
  await selectConnection(page, name);
  const connect = page
    .getByRole("main")
    .getByRole("button", { name: "Connect", exact: true });
  await connect.click();
}

export function uniqueName(prefix: string): string {
  return `${prefix}-${Date.now().toString(36)}`;
}
