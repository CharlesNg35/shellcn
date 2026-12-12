import { expectSeededFiles, test } from "../smoke";

test("smb smoke: lists the seeded tree and opens a 20k-entry folder", async ({
  page,
  connectLive,
}) => {
  await connectLive("smb");
  await expectSeededFiles(page);
});
