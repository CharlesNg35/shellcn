import { expectPaintedCanvas, test } from "../smoke";

test("vnc smoke: the remote desktop paints its framebuffer", async ({
  page,
  connectLive,
}) => {
  await connectLive("vnc");
  await expectPaintedCanvas(page);
});
