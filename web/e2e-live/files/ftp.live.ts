import { expectSeededFiles, test } from "../smoke";

test("ftp smoke: lists the seeded tree and opens a 20k-entry folder", async ({
  page,
  connectLive,
}) => {
  await connectLive("ftp");
  await expectSeededFiles(page);
});
