import { expectSeededFiles, test } from "../smoke";

test("webdav smoke: lists the seeded tree and opens a 20k-entry folder", async ({
  page,
  connectLive,
}) => {
  await connectLive("webdav");
  await expectSeededFiles(page);
});
