import { expectPaintedCanvas, test } from "../smoke";

test("rdp smoke: the remote desktop paints its framebuffer", async ({
  page,
  connectLive,
}) => {
  await connectLive("rdp");
  await expectPaintedCanvas(page);
});
