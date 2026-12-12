import { afterEach, describe, expect, it, vi } from "vitest";
import { readNDJSON, StreamStalledError } from "./ndjson";

const encoder = new TextEncoder();

function streamOf(
  chunks: Array<string | Uint8Array>,
): ReadableStream<Uint8Array> {
  return new ReadableStream({
    start(controller) {
      for (const c of chunks) {
        controller.enqueue(typeof c === "string" ? encoder.encode(c) : c);
      }
      controller.close();
    },
  });
}

function controlledStream() {
  let controller!: ReadableStreamDefaultController<Uint8Array>;
  const cancel = vi.fn();
  const stream = new ReadableStream<Uint8Array>({
    start(c) {
      controller = c;
    },
    cancel,
  });
  return {
    stream,
    cancel,
    push: (s: string) => controller.enqueue(encoder.encode(s)),
    close: () => controller.close(),
    fail: (err: unknown) => controller.error(err),
  };
}

async function collect(
  stream: ReadableStream<Uint8Array>,
): Promise<{ events: unknown[]; skipped: number }> {
  const events: unknown[] = [];
  const result = await readNDJSON(stream, (e) => events.push(e));
  return { events, skipped: result.skipped };
}

describe("readNDJSON", () => {
  afterEach(() => vi.useRealTimers());

  it("skips a malformed line and keeps reading", async () => {
    const { events, skipped } = await collect(
      streamOf(['{"a":1}\n{"a":\n', "not json\n", '42\n{"a":2}\n']),
    );
    expect(events).toEqual([{ a: 1 }, { a: 2 }]);
    expect(skipped).toBe(3);
  });

  it("joins lines split across chunks and handles CRLF", async () => {
    const { events } = await collect(
      streamOf(['{"t', 'ype":"x",', '"n":1}\r\n\r\n{"type"', ':"y"}\n']),
    );
    expect(events).toEqual([{ type: "x", n: 1 }, { type: "y" }]);
  });

  it("delivers a final line without a trailing newline", async () => {
    const { events } = await collect(streamOf(['{"a":1}\n{"a":2}']));
    expect(events).toEqual([{ a: 1 }, { a: 2 }]);
  });

  it("decodes multi-byte characters split across chunks", async () => {
    const bytes = encoder.encode('{"text":"héllo 👋 世界"}\n');
    const chunks: Uint8Array[] = [];
    for (let i = 0; i < bytes.length; i += 3)
      chunks.push(bytes.slice(i, i + 3));
    const { events } = await collect(streamOf(chunks));
    expect(events).toEqual([{ text: "héllo 👋 世界" }]);
  });

  it("aborts with a stall error when no bytes arrive in time", async () => {
    vi.useFakeTimers();
    const s = controlledStream();
    const events: unknown[] = [];
    const done = readNDJSON(s.stream, (e) => events.push(e), {
      stallTimeoutMs: 1000,
      stalledMessage: "stalled",
    });
    const settled = done.catch((e: unknown) => e);
    s.push('{"a":1}\n');
    await vi.advanceTimersByTimeAsync(900);
    s.push('{"a":2}\n');
    await vi.advanceTimersByTimeAsync(900);
    expect(events).toHaveLength(2);
    await vi.advanceTimersByTimeAsync(200);
    const err = await settled;
    expect(err).toBeInstanceOf(StreamStalledError);
    expect((err as Error).message).toBe("stalled");
    expect(s.cancel).toHaveBeenCalled();
    expect(vi.getTimerCount()).toBe(0);
  });

  it("keeps waiting while silence is expected", async () => {
    vi.useFakeTimers();
    const s = controlledStream();
    let waiting = true;
    const done = readNDJSON(s.stream, () => undefined, {
      stallTimeoutMs: 1000,
      isIdleExpected: () => waiting,
    });
    const settled = done.then(
      () => "ok",
      (e: unknown) => e,
    );
    await vi.advanceTimersByTimeAsync(5000);
    waiting = false;
    s.push('{"a":1}\n');
    s.close();
    expect(await settled).toBe("ok");
  });

  it("propagates an abort and leaves no timers behind", async () => {
    vi.useFakeTimers();
    const s = controlledStream();
    const done = readNDJSON(s.stream, () => undefined, {
      stallTimeoutMs: 1000,
    });
    const settled = done.catch((e: unknown) => e);
    const abort = new DOMException("aborted", "AbortError");
    s.fail(abort);
    expect(await settled).toBe(abort);
    expect(vi.getTimerCount()).toBe(0);
  });
});
