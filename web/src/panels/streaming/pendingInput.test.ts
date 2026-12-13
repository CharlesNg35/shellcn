import { afterEach, describe, expect, it, vi } from "vitest";
import { effectScope, nextTick, ref } from "vue";
import { ChannelStatus } from "@/stores/streamChannels";
import {
  INPUT_CHUNK,
  PENDING_INPUT_RETRY_MS,
  splitInput,
  usePendingInput,
} from "./pendingInput";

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

describe("splitInput", () => {
  it("keeps surrogate pairs whole and never starts a piece with NUL", () => {
    expect(splitInput("abcdef", 4)).toEqual(["abcd", "ef"]);
    expect(splitInput("abc😀def", 4)).toEqual(["abc", "😀de", "f"]);
    expect(splitInput("abc\0def", 3)).toEqual(["ab", "c\0d", "ef"]);
    expect(splitInput("short")).toEqual(["short"]);
  });

  it("sends a paste larger than one message in pieces, in order", () => {
    const { input, sent } = setup(ChannelStatus.Open);
    const paste = "x".repeat(INPUT_CHUNK * 2 + 5);
    input.write(paste);
    expect(sent.map((s) => s.length)).toEqual([INPUT_CHUNK, INPUT_CHUNK, 5]);
    expect(sent.join("")).toBe(paste);
  });

  it("finishes a paste that started even past the pending limit", () => {
    vi.useFakeTimers();
    const sent: string[] = [];
    const discarded = vi.fn();
    let calls = 0;
    const paste = "y".repeat(INPUT_CHUNK * 3);
    const scope = effectScope();
    const input = scope.run(() =>
      usePendingInput(
        ref(ChannelStatus.Open),
        (d) => (++calls === 2 ? false : (sent.push(d), true)),
        { limit: 16, onDiscard: discarded },
      ),
    )!;
    input.write(paste);
    vi.advanceTimersByTime(PENDING_INPUT_RETRY_MS);
    expect(discarded).not.toHaveBeenCalled();
    expect(sent.join("")).toBe(paste);
    scope.stop();
  });
});
