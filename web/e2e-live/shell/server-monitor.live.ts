import { expect, main, test } from "../smoke";

test("server monitor smoke: host summary and processes from a live agent", async ({
  page,
  connectLive,
}) => {
  await connectLive("server_monitor");
  await expect(main(page).getByText("Host summary")).toBeVisible({
    timeout: 20_000,
  });
  await expect(main(page).getByText("alpine", { exact: true })).toBeVisible();

  await main(page).getByRole("tab", { name: "Processes" }).click();
  await expect(main(page).getByText("shellcn-agent").first()).toBeVisible({
    timeout: 20_000,
  });
});
