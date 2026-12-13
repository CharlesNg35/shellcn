import { AxeBuilder } from "@axe-core/playwright";
import { expect, type Page } from "@playwright/test";

export interface A11yOptions {
  include?: string | string[];
  exclude?: string | string[];
  disableRules?: string[];
  impact?: ("minor" | "moderate" | "serious" | "critical")[];
}

export interface A11yViolation {
  id: string;
  impact: string | null | undefined;
  help: string;
  targets: string[];
}

const WCAG_TAGS = ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"];

// axe counts an expanded treeitem's nested group as its visible text, so a
// correctly labelled parent node reads as a label/content mismatch.
function isFalsePositive(id: string, html: string): boolean {
  return (
    id === "label-content-name-mismatch" &&
    /^<li[^>]*role="treeitem"[^>]*aria-expanded="true"/.test(html)
  );
}

export async function a11yViolations(
  page: Page,
  options: A11yOptions = {},
): Promise<A11yViolation[]> {
  let builder = new AxeBuilder({ page }).withTags(WCAG_TAGS);
  if (options.include) builder = builder.include(options.include);
  if (options.exclude) builder = builder.exclude(options.exclude);
  if (options.disableRules?.length) {
    builder = builder.disableRules(options.disableRules);
  }
  const impacts = options.impact ?? ["serious", "critical"];
  const results = await builder.analyze();
  return results.violations
    .filter((v) => impacts.includes(v.impact as (typeof impacts)[number]))
    .map((v) => ({
      id: v.id,
      impact: v.impact,
      help: v.help,
      targets: v.nodes
        .filter((n) => !isFalsePositive(v.id, n.html))
        .map((n) => n.target.join(" ")),
    }))
    .filter((v) => v.targets.length > 0);
}

// Fails on any serious or critical WCAG issue in the light and then the dark
// theme, restoring nothing: callers navigate away afterwards.
export async function expectNoA11yIssues(
  page: Page,
  name: string,
  options: A11yOptions = {},
): Promise<void> {
  for (const dark of [false, true]) {
    await page.evaluate(
      (d) => document.documentElement.classList.toggle("dark", d),
      dark,
    );
    await page.mouse.move(0, 0);
    await page.waitForTimeout(400);
    expect(
      await a11yViolations(page, options),
      `${name} (${dark ? "dark" : "light"}) has serious/critical axe issues`,
    ).toEqual([]);
  }
}
