import type { Locator, Page } from "@playwright/test";
import { live } from "../env";
import { fieldControl, openConnection, uniqueName } from "../fixtures";
import { expect, main, test } from "../smoke";

const ssh = live.targets.ssh;

async function openAddConnection(
  page: Page,
  protocol: string,
): Promise<Locator> {
  await page.goto("/");
  await page.getByRole("button", { name: "Add connection" }).click();
  const dialog = page.getByRole("dialog", { name: "Add connection" });
  await dialog.getByText(protocol, { exact: true }).first().click();
  return dialog;
}

test("ssh form reports invalid input, pins the host key on first use and connects", async ({
  page,
}) => {
  const name = uniqueName("forms-ssh");
  const dialog = await openAddConnection(page, "SSH");
  const create = dialog.getByRole("button", { name: "Create connection" });

  await (await fieldControl(dialog, "host")).fill("");
  await create.click();
  await expect(dialog.getByText("Name is required.")).toBeVisible();
  await expect(dialog.getByText("Host is required.").first()).toBeVisible();
  await expect(dialog.locator("#conn-name")).toBeFocused();

  await dialog.locator("#conn-name").fill(name);
  const host = await fieldControl(dialog, "host");
  await host.fill(ssh.host);
  await (await fieldControl(dialog, "password")).fill(ssh.password);
  await (await fieldControl(dialog, "user")).fill(ssh.user);
  await (await fieldControl(dialog, "port")).fill(String(ssh.port));
  await create.click();
  const hostKey = await fieldControl(dialog, "host_key");
  await expect(hostKey).toHaveAttribute("aria-invalid", "true");
  await expect(hostKey).toBeFocused();

  await dialog.getByRole("button", { name: "Fetch host key" }).click();
  const review = page.getByRole("dialog", { name: /Review pinned host key/i });
  await expect(review).toBeVisible({ timeout: 20_000 });
  await expect(review.getByText(/^SHA256:/)).toBeVisible();
  await expect(review.getByRole("button", { name: "Cancel" })).toBeFocused();
  await review.getByRole("button", { name: "Trust and pin" }).click();
  await expect(review).toBeHidden();
  await expect(await fieldControl(dialog, "host_key")).toHaveValue(
    /^(ssh|ecdsa)-\S+ AAAA/,
  );

  await create.click();
  await expect(dialog).toBeHidden();
  await openConnection(page, name);
  await expect(
    main(page).getByRole("button", { name: "Disconnect" }),
  ).toBeVisible({ timeout: 30_000 });
});

test("an edited connection dialog asks before discarding changes", async ({
  page,
}) => {
  const dialog = await openAddConnection(page, "SSH");
  await dialog.locator("#conn-name").fill(uniqueName("forms-dirty"));
  await page.keyboard.press("Escape");
  const discard = page.getByRole("alertdialog");
  await expect(discard).toBeVisible();
  await discard.getByRole("button", { name: "Keep editing" }).click();
  await expect(dialog).toBeVisible();
  await expect(dialog.locator("#conn-name")).not.toHaveValue("");
  await page.keyboard.press("Escape");
  await page
    .getByRole("alertdialog")
    .getByRole("button", { name: "Discard changes" })
    .click();
  await expect(dialog).toBeHidden();
});

test("the connection API returns field-located validation errors", async ({
  page,
}) => {
  await page.goto("/");
  const me = await page.request.get("/api/auth/me");
  const { csrfToken } = (await me.json()) as { csrfToken: string };
  const res = await page.request.post("/api/connections", {
    headers: { "X-CSRF-Token": csrfToken },
    data: {
      name: uniqueName("forms-api"),
      protocol: "ssh",
      transport: "direct",
      config: {
        host: "",
        port: 70000,
        user: ssh.user,
        auth: "password",
        password: ssh.password,
        host_key_verification: "insecure",
      },
      preserveCredentials: [],
      recording: {},
    },
  });
  expect(res.status()).toBe(400);
  const body = (await res.json()) as { fields?: { path: string }[] };
  expect(body.fields?.map((f) => f.path)).toEqual(
    expect.arrayContaining(["host", "port"]),
  );
});
