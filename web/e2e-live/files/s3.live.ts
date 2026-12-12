import { expect, expectSeededFiles, main, test } from "../smoke";

test("s3 smoke: lists seeded objects and the bucket list", async ({
  page,
  connectLive,
}) => {
  await connectLive("s3");
  await expectSeededFiles(page);

  await main(page).getByRole("tab", { name: "Buckets" }).click();
  await expect(main(page).getByText("empty-bucket").first()).toBeVisible({
    timeout: 20_000,
  });
});
