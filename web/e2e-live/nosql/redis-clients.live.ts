import { snapOverlay } from "../snap";
import { expect, grid, main, test } from "../smoke";

test("redis: closing a client connection is titled with what it closes", async ({
  page,
  connectLive,
}) => {
  await connectLive("redis");
  await main(page).getByRole("tab", { name: "Clients", exact: true }).click();
  const client = grid(page).getByRole("row").nth(1);
  await expect(client).toBeVisible({ timeout: 20_000 });
  await client.click({ button: "right" });
  await page.getByRole("menuitem", { name: "Kill connection" }).click();

  const dialog = page.getByRole("dialog", {
    name: /^Close client connection \d+ \(\d+\.\d+\.\d+\.\d+:\d+\)$/,
  });
  await expect(dialog).toBeVisible();
  await expect(dialog).toContainText(/^Close client connection \d+ \(/);
  await snapOverlay(page, "kill-connection-confirm");
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(dialog).toBeHidden();
});
