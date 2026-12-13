import type { Page } from "@playwright/test";
import { createLiveConnection } from "../connections";
import { openConnection } from "../fixtures";
import { expect, main, test } from "../smoke";
import { snap, snapOverlay } from "../snap";
import {
  SHELL_HOOK,
  enableShellIntegration,
  terminal,
  waitConnected,
  watchHookFrames,
} from "../terminal-helpers";

async function typeLine(page: Page, line: string): Promise<void> {
  await main(page).getByRole("tab", { name: "Terminal", exact: true }).click();
  await terminal(page).click();
  await page.keyboard.type(`${line}\n`);
}

function currentFolder(page: Page) {
  return main(page)
    .getByRole("navigation", { name: "Breadcrumb" })
    .locator('[aria-current="page"]');
}

const REMOTE = "db01.storage.eu-west-1.compute.internal";

test("the Files tab follows the shell's folder once the shell is set up by hand", async ({
  page,
}) => {
  const { name } = await createLiveConnection(page, "ssh");
  await openConnection(page, name);
  await waitConnected(page);
  // The server already reports its folder under its own host name, as vte.sh,
  // WezTerm or kitty integration does; Files must still follow, not pause.
  await typeLine(
    page,
    `PROMPT_COMMAND='printf "\\033]7;file://%s%s\\033\\\\\\\\" "$HOSTNAME" "$PWD"'`,
  );

  await main(page).getByRole("button", { name: "Terminal settings" }).click();
  await page.getByRole("button", { name: "Set up this shell…" }).click();
  await expect(
    page.locator('[data-test="shell-integration-line"]'),
  ).toContainText(SHELL_HOOK);
  await snapOverlay(page, "shell-integration-review");
  await page.getByRole("button", { name: "Type into this shell" }).click();
  await typeLine(page, "mkdir -p /tmp/follow-me/deeper && cd /tmp/follow-me");

  await main(page).getByRole("tab", { name: "Files", exact: true }).click();
  const follow = main(page).locator('[data-test="follow-shell"]');
  await expect(follow).toBeVisible();
  await expect(follow).toHaveAttribute("aria-pressed", "false");
  const hint = main(page).locator('[data-test="follow-shell-hint"]');
  await expect(hint).toContainText("Turn on Follow terminal");
  await snap(page, "files-follow-offered");

  await follow.click();
  await expect(follow).toHaveAttribute("aria-pressed", "true");
  await expect(hint).toBeHidden();
  await expect(currentFolder(page)).toHaveText("follow-me");
  await expect(main(page).getByText("deeper", { exact: true })).toBeVisible();
  await snap(page, "files-following");

  await typeLine(page, "cd deeper");
  await main(page).getByRole("tab", { name: "Files", exact: true }).click();
  await expect(currentFolder(page)).toHaveText("deeper");

  // A nested session (ssh db01) reports its own host: its folders are not on
  // this file system, so following pauses until the shell is back.
  await typeLine(
    page,
    `__shellcn_osc7() { printf '\\033]7;file://${REMOTE}%s\\033\\\\' "$PWD"; }; cd /etc`,
  );
  await main(page).getByRole("tab", { name: "Files", exact: true }).click();
  const paused = main(page).locator('[data-test="follow-shell-paused"]');
  await expect(paused).toHaveText(
    `Terminal is on ${REMOTE} — following paused`,
  );
  await expect(currentFolder(page)).toHaveText("deeper");
  // A long host name is cut short so the toolbar stays on one row.
  const filter = main(page).getByRole("searchbox", { name: "Filter files" });
  const [a, b] = [await follow.boundingBox(), await filter.boundingBox()];
  expect(Math.abs(a!.y + a!.height / 2 - (b!.y + b!.height / 2))).toBeLessThan(
    4,
  );
  await snap(page, "files-follow-paused");

  await typeLine(
    page,
    `__shellcn_osc7() { printf '\\033]7;file://%s\\033\\\\' "$PWD"; }; cd /tmp/follow-me/deeper/..`,
  );
  await main(page).getByRole("tab", { name: "Files", exact: true }).click();
  await expect(currentFolder(page)).toHaveText("follow-me");
  await expect(paused).toHaveText("");

  await follow.click();
  await typeLine(page, "cd /etc");
  await main(page).getByRole("tab", { name: "Files", exact: true }).click();
  await expect(currentFolder(page)).toHaveText("follow-me");
});

// An SSH server may run a Windows shell or a network device CLI, so its
// stream is not declared a POSIX shell.
test("with the preference on, a terminal not declared a POSIX shell is never typed into", async ({
  page,
}) => {
  await enableShellIntegration(page);
  const hookFrames = watchHookFrames(page);
  const { name } = await createLiveConnection(page, "ssh");
  await openConnection(page, name);
  await waitConnected(page);
  await typeLine(page, "cd /var");
  await page.waitForTimeout(2_000);

  expect(hookFrames()).toBe(0);
  await main(page).getByRole("tab", { name: "Files", exact: true }).click();
  await expect(main(page).locator('[data-test="follow-shell"]')).toHaveCount(0);
});
