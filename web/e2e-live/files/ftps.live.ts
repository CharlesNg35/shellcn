import { expectSeededFiles, test } from "../smoke";

test("ftps smoke: lists the seeded tree and opens a 20k-entry folder", async ({
  page,
  connectLive,
}) => {
  await connectLive("ftps");
  await expectSeededFiles(page);
});
