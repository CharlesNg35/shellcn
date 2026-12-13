import type { Page } from "@playwright/test";
import { docker, targetContainer } from "../docker";
import { uniqueName } from "../fixtures";
import {
  expandTree,
  expect,
  expectRow,
  grid,
  main,
  openTreeItem,
  test,
} from "../smoke";

const secret = uniqueName("live-integrity");

function kubectl(...args: string[]): string {
  return docker(
    "exec",
    targetContainer("k3s"),
    "kubectl",
    "-n",
    "live",
    ...args,
  );
}

function secretField(path: string): string {
  return kubectl("get", "secret", secret, "-o", `jsonpath={${path}}`);
}

async function replaceWord(page: Page, from: string, to: string) {
  const editor = main(page).getByRole("textbox", { name: "Code editor" });
  await editor.getByText(from, { exact: true }).first().dblclick();
  await page.keyboard.insertText(to);
}

test.beforeAll(() => {
  kubectl(
    "create",
    "secret",
    "generic",
    secret,
    "--from-literal=password=s3cret",
  );
  kubectl("label", "secret", secret, "app=first");
});

test.afterAll(() => {
  kubectl("delete", "secret", secret, "--ignore-not-found");
});

test("editing a Secret's YAML keeps its data and refuses stale saves", async ({
  page,
  connectLive,
  issues,
}) => {
  issues.allow(/status of 409 \(Conflict\)/);
  await connectLive("kubernetes");
  await expandTree(page, ["Config"]);
  await openTreeItem(page, "Secrets");
  await expectRow(page, secret);
  await grid(page).getByRole("row").filter({ hasText: secret }).first().click();
  await main(page).getByRole("tab", { name: "YAML" }).click();

  const editor = main(page).getByRole("textbox", { name: "Code editor" });
  await expect(editor).toContainText(/password: <redacted:[0-9a-f]{12}>/);
  await expect(editor).not.toContainText("czNjcmV0");

  await replaceWord(page, "first", "second");
  await main(page).getByRole("button", { name: "Save", exact: true }).click();
  await expect(main(page).getByText("Applied")).toBeVisible();
  expect(secretField(".metadata.labels.app")).toBe("second");
  expect(secretField(".data.password")).toBe("czNjcmV0");

  await replaceWord(page, "second", "mine");
  kubectl("label", "secret", secret, "app=theirs", "--overwrite");
  await expect(main(page).getByText(/changed on the server/)).toBeVisible();
  await main(page).getByRole("button", { name: "Save", exact: true }).click();
  const conflict = main(page).getByRole("alert").filter({
    hasText: "changed on the server since you loaded it",
  });
  await expect(conflict).toBeVisible();
  expect(secretField(".metadata.labels.app")).toBe("theirs");

  await conflict.getByRole("button", { name: "Overwrite" }).click();
  await expect(conflict).toBeHidden();
  expect(secretField(".metadata.labels.app")).toBe("mine");
  expect(secretField(".data.password")).toBe("czNjcmV0");
});
