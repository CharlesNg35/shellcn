import { execFileSync } from "node:child_process";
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
  issues,
}) => {
  // The missing host key is refused by the server, which the browser logs.
  issues.allow(/status of 400 \(Bad Request\)/);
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
  const review = page.getByRole("dialog", { name: /Review host key/i });
  await expect(review).toBeVisible({ timeout: 20_000 });
  await expect(review.getByText(/^SHA256:/).first()).toBeVisible();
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

// The server's Ed25519 fingerprint as `ssh` shows it, read independently of
// the app with ssh-keyscan.
function ed25519Fingerprint(): string {
  const line = execFileSync(
    "ssh-keyscan",
    ["-t", "ed25519", "-p", String(ssh.port), ssh.host],
    { encoding: "utf8", stdio: ["ignore", "pipe", "ignore"] },
  );
  const out = execFileSync("ssh-keygen", ["-l", "-E", "sha256", "-f", "-"], {
    input: line,
    encoding: "utf8",
  });
  const fingerprint = out.split(/\s+/)[1];
  if (!fingerprint?.startsWith("SHA256:")) {
    throw new Error(`no ed25519 fingerprint in: ${out}`);
  }
  return fingerprint;
}

test("a pasted Ed25519 fingerprint of a multi-key server connects and reviews as the same key", async ({
  page,
}) => {
  const fingerprint = ed25519Fingerprint();
  const name = uniqueName("forms-ed25519");
  const dialog = await openAddConnection(page, "SSH");
  await dialog.locator("#conn-name").fill(name);
  await (await fieldControl(dialog, "host")).fill(ssh.host);
  await (await fieldControl(dialog, "port")).fill(String(ssh.port));
  await (await fieldControl(dialog, "user")).fill(ssh.user);
  await (await fieldControl(dialog, "password")).fill(ssh.password);
  await (await fieldControl(dialog, "host_key")).fill(fingerprint);

  await dialog.getByRole("button", { name: "Fetch host key" }).click();
  const review = page.getByRole("dialog", { name: /Review host key/i });
  await expect(review.getByText(/matches the key already pinned/)).toBeVisible({
    timeout: 20_000,
  });
  await expect(review.getByText(fingerprint)).toBeVisible();
  await expect(review.getByText(/intercepting/)).toHaveCount(0);
  await review.getByRole("button", { name: "Done" }).click();
  await expect(await fieldControl(dialog, "host_key")).toHaveValue(fingerprint);

  await dialog.getByRole("button", { name: "Create connection" }).click();
  await expect(dialog).toBeHidden();
  await openConnection(page, name);
  await expect(
    main(page).getByRole("button", { name: "Disconnect" }),
  ).toBeVisible({ timeout: 30_000 });
});

// A key the server does not have, as if the pinned one were stale or the
// server had been replaced.
const otherKey =
  "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl";

test("a changed host key is flagged as possible interception, and replacing it pins the server's real key", async ({
  page,
}) => {
  const name = uniqueName("forms-changed-key");
  const dialog = await openAddConnection(page, "SSH");
  await dialog.locator("#conn-name").fill(name);
  await (await fieldControl(dialog, "host")).fill(ssh.host);
  await (await fieldControl(dialog, "port")).fill(String(ssh.port));
  await (await fieldControl(dialog, "user")).fill(ssh.user);
  await (await fieldControl(dialog, "password")).fill(ssh.password);
  const hostKey = await fieldControl(dialog, "host_key");
  await hostKey.fill(otherKey);

  await dialog.getByRole("button", { name: "Fetch host key" }).click();
  const review = page.getByRole("dialog", { name: /Review host key/i });
  await expect(review.getByText(/intercepting/)).toBeVisible({
    timeout: 20_000,
  });
  await review.getByRole("button", { name: "Replace pinned key" }).click();
  await expect(review).toBeHidden();
  await expect(hostKey).not.toHaveValue(otherKey);
  await expect(hostKey).toHaveValue(/^(ssh|ecdsa)-\S+ AAAA/);

  // Connecting proves the replacement is the server's real key.
  await dialog.getByRole("button", { name: "Create connection" }).click();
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

test("the ssh form works by keyboard alone and Enter focuses the first error", async ({
  page,
}) => {
  const dialog = await openAddConnection(page, "SSH");
  await dialog.locator("#conn-name").focus();
  await page.keyboard.type(uniqueName("forms-kbd"));
  await page.keyboard.press("Tab");
  await expect(dialog.locator('[role="combobox"]:focus')).toHaveCount(1);
  await page.keyboard.press("Tab");
  await page.keyboard.press("Enter");
  await expect(await fieldControl(dialog, "host")).toBeFocused();
});
