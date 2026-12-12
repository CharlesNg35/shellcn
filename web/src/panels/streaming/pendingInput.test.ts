import { afterEach, describe, expect, it, vi } from "vitest";
import { effectScope, nextTick, ref } from "vue";
import { ChannelStatus } from "@/stores/streamChannels";
import { PENDING_INPUT_RETRY_MS, usePendingInput } from "./pendingInput";

function setup(initial: ChannelStatus = ChannelStatus.Connecting, limit = 16) {
  const status = ref<ChannelStatus>(initial);
  const sent: string[] = [];
  const discarded = vi.fn();
  let accept = true;
  const scope = effectScope();
  const input = scope.run(() =>
    usePendingInput(
      status,
      (d) => {
        if (accept) sent.push(d);
        return accept;
      },
      { limit, onDiscard: discarded },
    ),
  )!;
  return {
    status,
    sent,
    input,
    discarded,
    scope,
    reject: () => (accept = false),
    allow: () => (accept = true),
  };
}

afterEach(() => vi.useRealTimers());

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

  it("on overflow discards everything and refuses input until the stream opens", async () => {
    const { status, input, sent, discarded } = setup(
      ChannelStatus.Connecting,
      8,
    );
    input.write("cd /x && ");
    input.write("12345");
    input.write("6789");
    input.write("\r");
    expect(discarded).toHaveBeenCalledTimes(1);
    expect(input.discarding.value).toBe(true);
    status.value = ChannelStatus.Open;
    await nextTick();
    expect(sent).toEqual([]);
    expect(input.discarding.value).toBe(false);
    input.write("ls\r");
    expect(sent).toEqual(["ls\r"]);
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

  it("retries a refused send without waiting for another keystroke", async () => {
    vi.useFakeTimers();
    const { input, sent, reject, allow, scope } = setup(ChannelStatus.Open);
    reject();
    input.write("a");
    input.write("\r");
    expect(sent).toEqual([]);
    allow();
    await vi.advanceTimersByTimeAsync(PENDING_INPUT_RETRY_MS);
    expect(sent).toEqual(["a", "\r"]);
    scope.stop();
  });
});
