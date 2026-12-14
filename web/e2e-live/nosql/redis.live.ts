import { expect, main, test } from "../smoke";
import { snap } from "../snap";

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

test("redis keys: the key pane toolbar stays on one line at 1440", async ({
  page,
  connectLive,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await connectLive("redis");
  await main(page).getByRole("tab", { name: "Keys" }).click();
  const filter = main(page).getByRole("textbox", { name: "Filter keys" });
  const refresh = main(page).getByRole("button", { name: "Refresh keys" });
  await expect(refresh).toBeVisible({ timeout: 30_000 });
  const rows = await Promise.all(
    [filter, refresh, main(page).getByRole("button", { name: "New" })].map(
      async (l) => {
        const box = (await l.boundingBox())!;
        return Math.round((box.y + box.height / 2) / 4);
      },
    ),
  );
  expect(new Set(rows).size, `toolbar rows ${rows.join(", ")}`).toBe(1);
  await snap(page, "kv-key-toolbar");
});
