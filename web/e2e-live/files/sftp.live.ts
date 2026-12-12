import { expectSeededFiles, main, test } from "../smoke";

test("sftp smoke: lists the seeded tree and opens a 20k-entry folder", async ({
  page,
  connectLive,
}) => {
  await connectLive("sftp");
  await main(page).getByText("data", { exact: true }).dblclick();
  await expectSeededFiles(page);
});
