import {
  test as base,
  expect,
  type Locator,
  type Page,
} from "@playwright/test";

const IGNORED_CONSOLE = [
  /Download the Vue Devtools/,
  // Live containers add docker bridges mid-run, which Chrome reports as a
  // network change on any request in flight.
  /net::ERR_NETWORK_CHANGED/,
  // The gateway holds every critical call until it carries the phrase it
  // names in its 428; the UI then asks for it and resends.
  /status of 428 \(Precondition Required\)/,
];

export interface BrowserIssues {
  errors: string[];
  allow: (pattern: RegExp) => void;
}

// What the page was showing when a test failed: a page that never booted (the
// splash, a chunk error, or an empty #app) reads differently from a slow panel.
async function bootState(page: Page): Promise<string> {
  return page
    .evaluate(() => {
      const app = document.getElementById("app");
      if (document.getElementById("boot-splash")) {
        return document
          .getElementById("boot-splash")!
          .hasAttribute("data-failed")
          ? "boot error shown"
          : "boot splash still up";
      }
      if (document.querySelector('[data-test="chunk-load-error"]'))
        return "chunk error shown";
      return app && !app.textContent?.trim() ? "empty #app" : "app mounted";
    })
    .catch((err: Error) => `unreadable: ${err.message}`);
}

export const test = base.extend<{ issues: BrowserIssues }>({
  issues: [
    async ({ page }, use, testInfo) => {
      const errors: string[] = [];
      const allowed: RegExp[] = [...IGNORED_CONSOLE];
      // Every failure is kept, allowed or not, so a flake leaves evidence:
      // ERR_NETWORK_CHANGED lines line up with other slots' docker churn.
      const trail: string[] = [];
      const at = () => new Date().toISOString().slice(11, 23);
      page.on("console", (msg) => {
        if (msg.type() !== "error") return;
        errors.push(`console: ${msg.text()}`);
        trail.push(`${at()} console: ${msg.text()}`);
      });
      page.on("pageerror", (err) => {
        errors.push(`pageerror: ${err.message}`);
        trail.push(`${at()} pageerror: ${err.message}`);
      });
      page.on("requestfailed", (req) =>
        trail.push(
          `${at()} requestfailed: ${req.method()} ${req.url()} ${req.failure()?.errorText ?? ""}`,
        ),
      );
      await use({ errors, allow: (pattern) => allowed.push(pattern) });
      if (testInfo.status !== testInfo.expectedStatus) {
        const state = await bootState(page);
        const body = [`url: ${page.url()}`, `state: ${state}`, ...trail].join(
          "\n",
        );
        await testInfo.attach("browser-diagnostics", {
          body,
          contentType: "text/plain",
        });
        const network = trail.filter((t) => t.includes("requestfailed"));
        console.log(
          `LIVE-DIAG ${testInfo.title} | ${state} | ${network.length} failed requests${network.length ? `: ${network.slice(0, 3).join(" ; ")}` : ""}`,
        );
      }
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
  | { toggle: boolean }
  | { probe: { label: string; confirm: string } };

export async function fieldControl(
  scope: Locator,
  key: string,
): Promise<Locator> {
  const field = `[data-field-path="${key}"]`;
  const wrapper = scope.locator(field).first();
  // A field in a collapsed group ("Advanced") is reached by opening the group.
  const folded = scope
    .locator("fieldset", { has: scope.page().locator(field) })
    .locator('legend button[aria-expanded="false"]');
  if (!(await wrapper.isVisible()) && (await folded.count()))
    await folded.first().click();
  const id = await wrapper.locator("label[for]").first().getAttribute("for");
  const byId = id ? scope.locator(`[id="${id}"]`) : null;
  if (byId && (await byId.count())) return byId;
  // Toggles render the id on a hidden input; reach them through their role.
  return wrapper.getByRole("switch");
}

async function fillField(
  page: Page,
  scope: Locator,
  key: string,
  value: FieldValue,
): Promise<void> {
  if (typeof value === "object" && "probe" in value) {
    await scope
      .locator(`[data-field-path="${key}"]`)
      .getByRole("button", { name: value.probe.label })
      .click();
    const review = page.getByRole("dialog", { name: /^Review / });
    await review.getByRole("button", { name: value.probe.confirm }).click();
    await expect(review).toBeHidden();
    return;
  }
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

// The sidebar renders only the rows in view, so narrow it like a user would,
// then pick the row named "Open <name>, <protocol>".
export async function selectConnection(
  page: Page,
  name: string,
  { goto = true }: { goto?: boolean } = {},
): Promise<void> {
  if (goto) await page.goto("/");
  const search = page.getByRole("searchbox", { name: "Filter connections" });
  // Below 1280px the sidebar is a rail without the filter, and below 768px it
  // is a drawer behind "Open navigation"; open whichever is there first.
  const opener = page
    .getByRole("button", { name: "Expand sidebar" })
    .or(page.getByRole("button", { name: "Open navigation" }));
  await expect(search.or(opener).first()).toBeVisible();
  if (!(await search.isVisible())) await opener.first().click();
  await search.fill(name);
  const escaped = name.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  await page
    .getByRole("navigation", { name: "Connections" })
    .getByRole("button", { name: new RegExp(`^Open ${escaped}\\s?(,|$)`) })
    .click();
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

// Calls the ShellCN API from inside the signed-in page, with its CSRF token.
export async function pageApi<T>(
  page: Page,
  method: string,
  path: string,
  body?: unknown,
): Promise<T> {
  return page.evaluate(
    async ({ method, path, body }) => {
      const me = await fetch("/api/auth/me").then((r) => r.json());
      const res = await fetch(`/api${path}`, {
        method,
        headers: {
          "Content-Type": "application/json",
          "X-CSRF-Token": me.csrfToken,
        },
        body: body === undefined ? undefined : JSON.stringify(body),
      });
      const text = await res.text();
      if (!res.ok) throw new Error(`${method} ${path}: ${res.status} ${text}`);
      return text ? JSON.parse(text) : undefined;
    },
    { method, path, body },
  ) as Promise<T>;
}
