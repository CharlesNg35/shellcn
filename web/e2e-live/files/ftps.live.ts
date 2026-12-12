import { expectSeededFiles, test } from "../smoke";

test("ftps smoke: lists the seeded tree and opens a 20k-entry folder", async ({
  page,
  connectLive,
  issues,
}) => {
  test.fail(
    true,
    "FTPS data connections fail against servers that require TLS session reuse",
  );
  issues.allow(/status of 503/);
  await connectLive("ftps");
  await expectSeededFiles(page);
});
