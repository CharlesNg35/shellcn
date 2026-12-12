import { test as base, expect, type Page } from "@playwright/test";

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

export type FieldValue = string | number | { select: string };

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
    const control = dialog.locator(`#field-${key}`);
    if (typeof value === "object") {
      await control.click();
      await page
        .getByRole("option", { name: value.select, exact: true })
        .click();
    } else {
      await control.fill(String(value));
    }
  }
  await dialog.getByRole("button", { name: "Create connection" }).click();
  await expect(dialog).toBeHidden();
}

export async function openConnection(page: Page, name: string): Promise<void> {
  await page.goto("/");
  await page.getByRole("button", { name }).first().click();
  const connect = page
    .getByRole("main")
    .getByRole("button", { name: "Connect", exact: true });
  await connect.click();
}

export function uniqueName(prefix: string): string {
  return `${prefix}-${Date.now().toString(36)}`;
}
