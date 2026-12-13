import type { Browser, Page } from "@playwright/test";
import { live as liveEnv } from "../env";
import { docker, targetContainer } from "../docker";
import { fieldControl, uniqueName } from "../fixtures";
import { snap, snapAtWidths, snapCurrent } from "../snap";
import {
  confirmTypedName,
  expandTree,
  expect,
  expectRow,
  grid,
  main,
  openTreeItem,
  test,
} from "../smoke";

function kubectl(...args: string[]): string {
  return docker("exec", targetContainer("k3s"), "kubectl", ...args);
}

function live(...args: string[]): string {
  return kubectl("-n", "live", ...args);
}

function row(page: Page, text: string | RegExp) {
  return grid(page).getByRole("row").filter({ hasText: text }).first();
}

// A separate signed-in browser, so signing out leaves the suite's shared
// session alone.
async function signedInPage(browser: Browser, baseURL: string): Promise<Page> {
  const context = await browser.newContext({
    baseURL,
    storageState: { cookies: [], origins: [] },
  });
  const page = await context.newPage();
  await page.goto("/");
  await page.locator("#login-username").fill(liveEnv.admin.username);
  await page
    .locator("input[type=password]")
    .first()
    .fill(liveEnv.admin.password);
  await page.keyboard.press("Enter");
  const remindLater = page.getByRole("button", { name: "Remind me later" });
  const addConnection = page.getByRole("button", { name: "Add connection" });
  await remindLater.or(addConnection).first().waitFor();
  if (await remindLater.isVisible()) await remindLater.click();
  return page;
}

function storedScopes(page: Page): Promise<string[]> {
  return page.evaluate(() =>
    Object.keys(localStorage).filter((k) => k.startsWith("shellcn:scope:")),
  );
}

async function openRow(page: Page, text: string): Promise<void> {
  await expect(row(page, text)).toBeVisible({ timeout: 30_000 });
  await row(page, text).click();
}

async function tab(page: Page, name: string): Promise<void> {
  await main(page).getByRole("tab", { name, exact: true }).click();
}

async function chooseNamespace(page: Page, ns: string): Promise<void> {
  const box = page.getByRole("combobox", { name: "Namespace" });
  await box.click();
  await box.fill(ns);
  await page.getByRole("option", { name: ns, exact: true }).click();
}

test.describe("kubernetes pro", () => {
  const deploy = uniqueName("pro-web");
  const cron = uniqueName("pro-cron");
  const secret = uniqueName("pro-secret");
  const config = uniqueName("pro-config");

  test.beforeAll(() => {
    live("create", "deployment", deploy, "--image=nginx:1.27-alpine");
    live("rollout", "status", `deploy/${deploy}`, "--timeout=120s");
    live("set", "image", `deploy/${deploy}`, "nginx=nginx:1.27");
    live(
      "annotate",
      `deploy/${deploy}`,
      "kubernetes.io/change-cause=bump to 1.27",
    );
    live("rollout", "status", `deploy/${deploy}`, "--timeout=120s");
    live(
      "create",
      "cronjob",
      cron,
      "--image=busybox:1.36",
      // Yearly, so the schedule never adds a Job while the specs run; the
      // Jobs tab starts empty and only "Trigger now" creates one.
      "--schedule=0 3 1 1 *",
      "--",
      "true",
    );
    live(
      "create",
      "secret",
      "generic",
      secret,
      "--from-literal=password=s3cret-value",
    );
    live("create", "configmap", config, "--from-literal=mode=fast");
  });

  test.afterAll(() => {
    live(
      "delete",
      `deploy/${deploy}`,
      `cronjob/${cron}`,
      `secret/${secret}`,
      `configmap/${config}`,
      "--ignore-not-found",
      "--wait=false",
    );
  });

  test("namespace filter survives a reload", async ({ page, connectLive }) => {
    await connectLive("kubernetes");
    await expandTree(page, ["Workloads"]);
    await openTreeItem(page, "Pods");
    await expectRow(page, "coredns");
    await chooseNamespace(page, "live");
    await expect(row(page, "coredns")).toBeHidden({ timeout: 20_000 });
    await expectRow(page, "live-web");
    await page.reload();
    await main(page)
      .getByRole("button", { name: "Connect", exact: true })
      .click();
    await expect(page.getByRole("combobox", { name: "Namespace" })).toHaveValue(
      "live",
      { timeout: 30_000 },
    );
    await expandTree(page, ["Workloads"]);
    await openTreeItem(page, "Pods");
    await expectRow(page, "live-web");
    await expect(row(page, "coredns")).toBeHidden();
    await snapAtWidths(page, "pods-scoped-to-live");
  });

  test("signing out after a reload forgets the namespace filter", async ({
    page,
    browser,
    baseURL,
    connectLive,
  }) => {
    await connectLive("kubernetes");
    const workspace = new URL(page.url()).pathname;
    const other = await signedInPage(browser, baseURL!);
    try {
      await other.goto(workspace);
      await main(other)
        .getByRole("button", { name: "Connect", exact: true })
        .click();
      await chooseNamespace(other, "live");
      await expect.poll(() => storedScopes(other)).toHaveLength(1);
      await other.reload();
      await expect(other.getByRole("button", { name: "Sign out" })).toBeVisible(
        { timeout: 30_000 },
      );
      await other.getByRole("button", { name: "Sign out" }).click();
      await expect(other.locator("#login-username")).toBeVisible();
      expect(await storedScopes(other)).toEqual([]);
    } finally {
      await other.context().close();
    }
  });

  test("rollout history, roll back to a revision, pause and resume", async ({
    page,
    connectLive,
  }) => {
    await connectLive("kubernetes");
    await expandTree(page, ["Workloads"]);
    await openTreeItem(page, "Deployments");
    await expect(row(page, deploy)).toContainText("Available", {
      timeout: 60_000,
    });
    await openRow(page, deploy);
    await tab(page, "History");
    await expect(row(page, "bump to 1.27")).toContainText("nginx:1.27");
    await expect(row(page, "nginx:1.27-alpine")).toBeVisible();
    await snapAtWidths(page, "deployment-history");

    await row(page, "nginx:1.27-alpine").click();
    await main(page)
      .getByRole("button", { name: "Roll back to this revision" })
      .click();
    const dialog = page.getByRole("dialog");
    await expect(dialog).toContainText(`${deploy} to revision 1`);
    await snapCurrent(page, "rollback-confirm");
    await dialog
      .getByRole("button", { name: "Roll back to this revision" })
      .click();
    await expect
      .poll(
        () =>
          live(
            "get",
            `deploy/${deploy}`,
            "-o",
            "jsonpath={.spec.template.spec.containers[0].image}",
          ),
        { timeout: 30_000 },
      )
      .toBe("nginx:1.27-alpine");
    await expect(row(page, /^\s*3/)).toBeVisible({ timeout: 30_000 });

    await main(page).getByRole("button", { name: "Rollout" }).click();
    await page.getByRole("menuitem", { name: "Pause rollout" }).click();
    await expect
      .poll(
        () => live("get", `deploy/${deploy}`, "-o", "jsonpath={.spec.paused}"),
        { timeout: 20_000 },
      )
      .toBe("true");
    await expect(main(page).getByText("Paused").first()).toBeVisible({
      timeout: 20_000,
    });
    await snap(page, "deployment-paused");
    await main(page).getByRole("button", { name: "Rollout" }).click();
    await page.getByRole("menuitem", { name: "Resume rollout" }).click();
    await expect
      .poll(
        () => live("get", `deploy/${deploy}`, "-o", "jsonpath={.spec.paused}"),
        { timeout: 20_000 },
      )
      .not.toBe("true");
  });

  test("suspend a CronJob and see the Jobs it created", async ({
    page,
    connectLive,
  }) => {
    await connectLive("kubernetes");
    await expandTree(page, ["Workloads"]);
    await openTreeItem(page, "CronJobs");
    await openRow(page, cron);
    await tab(page, "Jobs");
    await expect(
      main(page).getByText("This CronJob has not created any Jobs yet."),
    ).toBeVisible();
    await main(page).getByRole("button", { name: "Trigger now" }).click();
    await page
      .getByRole("dialog")
      .getByRole("button", { name: "Trigger now" })
      .click();
    await main(page).getByRole("button", { name: "Refresh" }).first().click();
    await expect(row(page, `${cron}-manual`)).toBeVisible({ timeout: 30_000 });
    await snapAtWidths(page, "cronjob-jobs");

    await main(page).getByRole("button", { name: "Suspend" }).click();
    await page
      .getByRole("dialog")
      .getByRole("button", { name: "Suspend" })
      .click();
    await expect
      .poll(
        () => live("get", `cronjob/${cron}`, "-o", "jsonpath={.spec.suspend}"),
        { timeout: 20_000 },
      )
      .toBe("true");
    await expect(
      main(page).getByRole("button", { name: "Resume" }),
    ).toBeVisible({ timeout: 20_000 });
  });

  test("Secret data: keys without values, audited reveal, edit and add", async ({
    page,
    connectLive,
  }) => {
    await connectLive("kubernetes");
    await expandTree(page, ["Config"]);
    await openTreeItem(page, "Secrets");
    await openRow(page, secret);
    await tab(page, "Data");
    await expect(row(page, "password")).toBeVisible();
    await expect(main(page)).not.toContainText("s3cret-value");
    await expect(main(page).locator('[data-test="table-note"]')).toContainText(
      "audit log",
    );
    await snapAtWidths(page, "secret-data-hidden");

    const secretValue = () =>
      Buffer.from(
        live("get", "secret", secret, "-o", "jsonpath={.data.password}"),
        "base64",
      ).toString();
    // Twice in a row: each save is checked on the Secret's resourceVersion,
    // which the Data table refreshes when the editor closes.
    for (const [from, to] of [
      ["s3cret-value", "rotated-value"],
      ["rotated-value", "rotated-twice"],
    ]) {
      await row(page, "password").click();
      await main(page).getByRole("button", { name: "Reveal value" }).click();
      // Dialogs cross-fade, so each is picked by its exact accessible name.
      const confirm = page.getByRole("dialog", {
        name: new RegExp(`^Reveal value password in ${secret}`),
      });
      await expect(confirm).toContainText("audit log");
      await confirm.getByRole("button", { name: "Reveal value" }).click();
      const dialog = page.getByRole("dialog", {
        name: `password in ${secret} · Reveal value`,
        exact: true,
      });
      await expect(dialog).toBeVisible();
      const editor = dialog.getByRole("textbox", { name: "Code editor" });
      await expect(editor).toContainText(from, { timeout: 20_000 });
      if (from === "s3cret-value") await snapCurrent(page, "secret-revealed");
      await editor.getByText(from).dblclick();
      await page.keyboard.press("ControlOrMeta+a");
      await page.keyboard.insertText(to);
      await dialog.getByRole("button", { name: "Save" }).click();
      await confirmTypedName(page);
      await expect(dialog).toBeHidden({ timeout: 20_000 });
      await expect.poll(secretValue, { timeout: 20_000 }).toBe(to);
    }

    await main(page).getByRole("button", { name: "Add key" }).click();
    const form = page.getByRole("dialog");
    await (await fieldControl(form, "key")).fill("token");
    await (await fieldControl(form, "value")).fill("t0ken");
    await form.getByRole("button", { name: "Add key" }).click();
    await expect(row(page, "token")).toBeVisible({ timeout: 20_000 });
    expect(
      Buffer.from(
        live("get", "secret", secret, "-o", "jsonpath={.data.token}"),
        "base64",
      ).toString(),
    ).toBe("t0ken");
  });

  test("ConfigMap value edit and typed delete", async ({
    page,
    connectLive,
  }) => {
    await connectLive("kubernetes");
    await expandTree(page, ["Config"]);
    await openTreeItem(page, "Config Maps");
    await openRow(page, config);
    await tab(page, "Data");
    await expect(row(page, "mode")).toContainText("fast");
    await row(page, "mode").click();
    await main(page).getByRole("button", { name: "Edit value" }).click();
    const editor = page
      .getByRole("dialog")
      .getByRole("textbox", { name: "Code editor" });
    await editor.getByText("fast").dblclick();
    await page.keyboard.insertText("slow");
    await page
      .getByRole("dialog")
      .getByRole("button", { name: "Save" })
      .click();
    await expect
      .poll(() =>
        live("get", "configmap", config, "-o", "jsonpath={.data.mode}"),
      )
      .toBe("slow");
    await page.keyboard.press("Escape");

    await main(page)
      .getByRole("button", { name: "Delete", exact: true })
      .click();
    const dialog = page.getByRole("dialog");
    const go = dialog.getByRole("button", { name: "Delete" });
    await go.click();
    await expect(dialog.locator("label strong")).toHaveText(config);
    await expect(go).toBeDisabled();
    await dialog.getByRole("textbox").fill(config);
    await snapCurrent(page, "typed-delete");
    await go.click();
    await expect
      .poll(() =>
        live("get", "configmap", config, "--ignore-not-found", "-o", "name"),
      )
      .toBe("");
  });

  test("an open object deleted elsewhere is marked gone in place", async ({
    page,
    connectLive,
  }) => {
    const name = uniqueName("gone").toLowerCase();
    live("create", "configmap", name, "--from-literal=mode=fast");
    await connectLive("kubernetes");
    await expandTree(page, ["Config"]);
    await openTreeItem(page, "Config Maps");
    await openRow(page, name);
    await tab(page, "Data");
    await expect(row(page, "mode")).toContainText("fast");
    await expect(main(page).locator('[data-test="detail-gone"]')).toHaveCount(
      0,
    );

    live("delete", "configmap", name);
    const gone = main(page).locator('[data-test="detail-gone"]');
    await expect(gone).toBeVisible({ timeout: 30_000 });
    await expect(gone).toContainText("no longer exists");
    await expect(main(page).getByRole("heading", { name })).toBeVisible();
    await snapCurrent(page, "detail-gone");
  });

  test("pod containers and node conditions", async ({ page, connectLive }) => {
    await connectLive("kubernetes");
    await expandTree(page, ["Workloads"]);
    await openTreeItem(page, "Pods");
    await openRow(page, "live-web");
    await tab(page, "Containers");
    await expect(row(page, "nginx:1.27-alpine")).toContainText("Running");
    await snapAtWidths(page, "pod-containers");
    await openTreeItem(page, "Nodes");
    await expect(grid(page).getByRole("row").nth(1)).toBeVisible();
    await snapAtWidths(page, "nodes-list");
    await grid(page).getByRole("row").nth(1).click();
    await tab(page, "Conditions");
    await expect(row(page, "Ready")).toContainText("Healthy");
    await snapAtWidths(page, "node-conditions");
  });
});
