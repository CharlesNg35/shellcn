import type { Page } from "@playwright/test";
import { fieldControl, uniqueName } from "../fixtures";
import {
  expect,
  main,
  terminalShows,
  test,
  typeInTerminal,
  waitForPrompt,
} from "../smoke";

// Records every terminal status the page shows from now on.
async function watchTerminalStatus(
  page: Page,
): Promise<() => Promise<string[]>> {
  await page.evaluate(() => {
    const w = window as unknown as { __statuses: string[] };
    w.__statuses = [];
    const seen = () => {
      const el = document.querySelector('[data-test="terminal-status"]');
      const text = el?.textContent?.trim() ?? "";
      if (text && w.__statuses.at(-1) !== text) w.__statuses.push(text);
    };
    seen();
    new MutationObserver(seen).observe(document.body, {
      subtree: true,
      childList: true,
      characterData: true,
    });
  });
  return () =>
    page.evaluate(
      () => (window as unknown as { __statuses: string[] }).__statuses,
    );
}

async function editConnection(
  page: Page,
  change: (dialog: ReturnType<Page["getByRole"]>) => Promise<void>,
): Promise<void> {
  await page
    .getByRole("button", { name: "Edit connection", exact: true })
    .first()
    .click();
  const dialog = page.getByRole("dialog", { name: /Edit connection/i });
  await change(dialog);
  await dialog.getByRole("button", { name: "Save changes" }).click();
  await expect(dialog).toBeHidden();
}

test("saving a name or a snippet keeps the terminal; a new host reconnects it on its own", async ({
  page,
  connectLive,
}) => {
  test.setTimeout(120_000);
  await connectLive("ssh");
  await waitForPrompt(page);
  const statuses = await watchTerminalStatus(page);

  await editConnection(page, (dialog) =>
    dialog.locator("#conn-name").fill(uniqueName("renamed-ssh")),
  );
  await main(page).getByRole("tab", { name: "Snippets" }).click();
  await main(page).getByRole("button", { name: "New snippet" }).click();
  const form = page.getByRole("dialog");
  await form.getByLabel("Name").fill(uniqueName("keep-probe"));
  await form.getByLabel("Command").fill("uptime");
  await form
    .getByRole("button", { name: /^(Save|Create|New snippet)$/ })
    .click();
  await expect(form).toBeHidden();
  await main(page).getByRole("tab", { name: "Terminal" }).click();

  await typeInTerminal(page, "echo kept-$((6*7))");
  await terminalShows(page, "kept-42");
  expect(await statuses()).toEqual(["Connected"]);
  await expect(
    page
      .getByRole("button", { name: "Disconnect" })
      .locator('[data-test="session-presence"]'),
  ).toHaveClass(/emerald/);

  await editConnection(page, async (dialog) => {
    await (await fieldControl(dialog, "host")).fill("localhost");
  });
  await expect
    .poll(async () => (await statuses()).slice(1).join(" > "))
    .toMatch(/Reconnect.* > Connected$/);
  await waitForPrompt(page);
  await typeInTerminal(page, "echo again-$((7*7))");
  await terminalShows(page, "again-49");
});
