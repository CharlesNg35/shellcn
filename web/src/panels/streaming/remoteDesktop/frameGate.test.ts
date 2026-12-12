import { describe, expect, it } from "vitest";
import { gateFrameRequests } from "./frameGate";

function frameRequest(incremental = 1): Uint8Array {
  return new Uint8Array([3, incremental, 0, 0, 0, 0, 4, 0, 3, 0]);
}

function socket() {
  const sent: Uint8Array[] = [];
  const s = {
    send(data: string | ArrayBufferLike | Blob | ArrayBufferView) {
      sent.push(new Uint8Array(data as ArrayBuffer));
    },
  };
  return { s, sent };
}

describe("frame request gate", () => {
  it("passes everything through until armed", () => {
    const { s, sent } = socket();
    const gate = gateFrameRequests(s);
    gate.setPaused(true);
    s.send(frameRequest());
    expect(sent).toHaveLength(1);
  });

  it("holds frame requests while paused and sends the latest on resume", () => {
    const { s, sent } = socket();
    const gate = gateFrameRequests(s);
    gate.arm();
    gate.setPaused(true);
    const shared = new Uint8Array(64);
    shared.set(frameRequest(), 0);
    s.send(new Uint8Array(shared.buffer, 0, 10));
    shared.fill(0);
    s.send(new Uint8Array([5, 0, 0, 1, 0, 1]));
    expect(sent.map((m) => m[0])).toEqual([5]);

    gate.setPaused(false);
    expect(sent).toHaveLength(2);
    expect([...sent[1]]).toEqual([...frameRequest()]);
    gate.setPaused(false);
    expect(sent).toHaveLength(2);
  });

  it("keeps a held full refresh and the union of held rectangles", () => {
    const { s, sent } = socket();
    const gate = gateFrameRequests(s);
    gate.arm();
    gate.setPaused(true);
    s.send(new Uint8Array([3, 0, 0, 0, 0, 0, 4, 0, 3, 0]));
    s.send(new Uint8Array([3, 1, 0, 10, 0, 20, 0, 5, 0, 5]));
    s.send(new Uint8Array([3, 1, 5, 0, 0, 0, 0, 1, 0, 1]));
    expect(sent).toHaveLength(0);

    gate.setPaused(false);
    expect(sent).toHaveLength(1);
    expect([...sent[0]]).toEqual([3, 0, 0, 0, 0, 0, 5, 1, 3, 0]);
  });

  it("does not hold other ten-byte messages", () => {
    const { s, sent } = socket();
    const gate = gateFrameRequests(s);
    gate.arm();
    gate.setPaused(true);
    s.send(new Uint8Array([150, 1, 0, 0, 0, 0, 4, 0, 3, 0]));
    expect(sent).toHaveLength(1);
  });
});
