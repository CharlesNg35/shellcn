import type { Page } from "@playwright/test";
import { docker, targetContainer } from "../docker";
import { uniqueName } from "../fixtures";
import { expect, expectRow, grid, main, openTreeItem, test } from "../smoke";
import { snap, snapCurrent } from "../snap";

const engine = targetContainer("docker");
const registry = "registry:5000";
const privateImage = `${registry}/private/alpine:3.20`;

async function pull(page: Page, ref: string): Promise<void> {
  await openTreeItem(page, "Images");
  await main(page)
    .getByRole("button", { name: "Pull image", exact: true })
    .first()
    .click();
  const form = page.getByRole("dialog");
  await form.getByRole("combobox").first().fill(ref);
  await form.getByRole("button", { name: /Pull/ }).last().click();
}

test("docker registries: a private image pulls only with the connection's registry login", async ({
  page,
  connectLive,
}) => {
  test.setTimeout(240_000);
  const removeImage = () =>
    docker(
      "exec",
      engine,
      "sh",
      "-c",
      `docker image rm ${privateImage} >/dev/null 2>&1 || true`,
    );
  removeImage();
  await page.setViewportSize({ width: 1440, height: 1000 });
  await connectLive("docker");

  await openTreeItem(page, "Registries");
  await expect(
    main(page).getByText("No registry logins. Add them under Registry logins"),
  ).toBeVisible();
  await snap(page, "registries-empty");

  await pull(page, privateImage);
  await expect(
    page
      .getByText(
        `add a login for ${registry} under Registry logins in this connection's settings`,
      )
      .first(),
  ).toBeVisible({ timeout: 60_000 });
  await snapCurrent(page, "pull-refused");

  await page
    .getByRole("button", { name: "Edit connection", exact: true })
    .first()
    .click();
  const settings = page.getByRole("dialog", { name: /Edit connection/i });
  await settings.getByRole("button", { name: "New credential" }).click();
  const credential = page.getByRole("dialog", { name: "New credential" });
  await credential.locator("#cred-name").fill(uniqueName("live-registry"));
  await credential.getByLabel(/^Registry/).fill(registry);
  await credential.getByLabel("Username").fill("live");
  await credential
    .getByLabel("Password or access token")
    .fill("live-registry-pass");
  await snapCurrent(page, "registry-login-credential");
  await credential.getByRole("button", { name: "Create credential" }).click();
  await expect(credential).toBeHidden();
  await expect(
    settings.getByText(/live-registry.*Container registry/),
  ).toBeVisible();
  await snapCurrent(page, "registry-logins-field");
  await settings.getByRole("button", { name: "Save changes" }).click();
  await expect(settings).toBeHidden();
  await expect(
    main(page).getByRole("button", { name: "Disconnect" }),
  ).toBeVisible({ timeout: 30_000 });

  await openTreeItem(page, "Registries");
  await expectRow(page, registry);
  const row = grid(page).getByRole("row").filter({ hasText: registry }).first();
  await expect(row).toContainText("live");
  await expect(grid(page)).not.toContainText("live-registry-pass");
  await row.getByRole("button", { name: "Row actions" }).click();
  await page.getByRole("menuitem", { name: "Check login" }).click();
  await expect(
    page.getByText(`Login for ${registry} works`).first(),
  ).toBeVisible({ timeout: 30_000 });
  // The refused pull's panel is stale now that the login works.
  await expect(
    page.locator("[data-bottom-dock]").getByText("no basic auth credentials"),
  ).toHaveCount(0);
  await snap(page, "registries-checked");

  try {
    await pull(page, privateImage);
    await expect(page.getByText(`Pulled ${privateImage}`)).toBeVisible({
      timeout: 120_000,
    });
    await snapCurrent(page, "pull-with-login");
    expect(
      docker("exec", engine, "docker", "image", "ls", "-q", privateImage),
    ).not.toBe("");
  } finally {
    removeImage();
  }
});
