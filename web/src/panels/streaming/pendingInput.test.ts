import { describe, expect, it } from "vitest";
import { nextTick, ref } from "vue";
import { ChannelStatus } from "@/stores/streamChannels";
import { usePendingInput } from "./pendingInput";

function setup(initial: ChannelStatus = ChannelStatus.Connecting, limit = 16) {
  const status = ref<ChannelStatus>(initial);
  const sent: string[] = [];
  let accept = true;
  const input = usePendingInput(
    status,
    (d) => {
      if (accept) sent.push(d);
      return accept;
    },
    limit,
  );
  return {
    status,
    sent,
    input,
    reject: () => (accept = false),
    allow: () => (accept = true),
  };
}

describe("usePendingInput", () => {
  it("sends straight through once open", () => {
    const { input, sent } = setup(ChannelStatus.Open);
    input.write("ls\r");
    expect(sent).toEqual(["ls\r"]);
  });

  it("buffers keystrokes typed while connecting and flushes them in order", async () => {
    const { status, input, sent } = setup();
    input.write("echo ");
    input.write("hi\r");
    expect(sent).toEqual([]);
    expect(input.pending.value).toBe(true);
    status.value = ChannelStatus.Open;
    await nextTick();
    expect(sent).toEqual(["echo ", "hi\r"]);
    expect(input.pending.value).toBe(false);
  });

  it("bounds the buffer and drops input past the limit", async () => {
    const { status, input, sent } = setup(ChannelStatus.Connecting, 8);
    input.write("12345");
    input.write("6789");
    input.write("abc");
    status.value = ChannelStatus.Open;
    await nextTick();
    expect(sent).toEqual(["12345", "abc"]);
  });

  it("discards buffered input when the stream fails", async () => {
    const { status, input, sent } = setup();
    input.write("secret\r");
    status.value = ChannelStatus.Error;
    await nextTick();
    input.write("more");
    status.value = ChannelStatus.Open;
    await nextTick();
    expect(sent).toEqual([]);
  });

  it("keeps order when a send is refused and retries on the next write", () => {
    const { input, sent, reject, allow } = setup(ChannelStatus.Open);
    reject();
    input.write("a");
    allow();
    input.write("b");
    expect(sent).toEqual(["a", "b"]);
  });
});
