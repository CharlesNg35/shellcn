import { expect, main, test } from "../smoke";

test("redis smoke: overview and keys come from the seeded server", async ({
  page,
  connectLive,
}) => {
  await connectLive("redis");
  await expect(main(page).getByText("Server summary")).toBeVisible({
    timeout: 20_000,
  });

  await main(page).getByRole("tab", { name: "Keys" }).click();
  await expect(
    main(page)
      .getByText(/^(user|session|queue|tags|leaderboard|big):/)
      .first(),
  ).toBeVisible({
    timeout: 30_000,
  });
});
