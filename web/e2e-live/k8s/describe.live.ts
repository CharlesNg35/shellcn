import { docker, targetContainer } from "../docker";
import { uniqueName } from "../fixtures";
import { snap } from "../snap";
import {
  expandTree,
  expect,
  expectRow,
  grid,
  main,
  openTreeItem,
  test,
} from "../smoke";

const secret = uniqueName("live-describe");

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

test.beforeAll(() => {
  kubectl(
    "create",
    "secret",
    "generic",
    secret,
    "--from-literal=password=s3cret",
  );
});

test.afterAll(() => {
  kubectl("delete", "secret", secret, "--ignore-not-found");
});

test("a resource's Describe tab reads like kubectl describe, and a Secret shows sizes, never values", async ({
  page,
  connectLive,
}) => {
  await connectLive("kubernetes");
  await expandTree(page, ["Workloads"]);
  await openTreeItem(page, "Pods");
  await expectRow(page, "live-web");
  await grid(page)
    .getByRole("row")
    .filter({ hasText: "live-web" })
    .first()
    .click();
  await main(page).getByRole("tab", { name: "Describe" }).click();

  const editor = main(page).getByRole("textbox", { name: "Code editor" });
  for (const line of [
    /Name:\s+live-web/,
    /Namespace:\s+live/,
    /Containers:/,
    /Conditions:/,
    /Events:/,
  ]) {
    await expect(editor).toContainText(line);
  }
  await expect(
    main(page).getByRole("button", { name: "Save", exact: true }),
  ).toHaveCount(0);
  await snap(page, "describe-pod");

  await expandTree(page, ["Config"]);
  await openTreeItem(page, "Secrets");
  await expectRow(page, secret);
  await grid(page).getByRole("row").filter({ hasText: secret }).first().click();
  await main(page).getByRole("tab", { name: "Describe" }).click();
  await expect(editor).toContainText(/password:\s+6 bytes/);
  await expect(editor).not.toContainText("s3cret");
  await snap(page, "describe-secret");
});
