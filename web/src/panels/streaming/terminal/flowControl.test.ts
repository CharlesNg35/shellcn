import { describe, expect, it, vi } from "vitest";
import {
  ACK_MIN,
  ACK_STEP,
  FLOW_HIGH_WATERMARK,
  HIDDEN_ACK_BYTES,
  HIDDEN_ACK_MS,
  PENDING_OUTPUT_LIMIT,
  TerminalOutput,
  type FlowSignal,
} from "./flowControl";

class FakeTerm {
  written: string[] = [];
  callbacks: Array<() => void> = [];
  write(data: string, cb?: () => void) {
    this.written.push(data);
    if (cb) this.callbacks.push(cb);
  }
  drain() {
    for (const cb of this.callbacks.splice(0)) cb();
  }
}

function setup(connected = true) {
  const signals: FlowSignal[] = [];
  const out = new TerminalOutput((s) => {
    signals.push(s);
    return connected;
  });
  return { out, signals };
}

const chunk = "x".repeat(32 * 1024);

describe("TerminalOutput", () => {
  it("pauses above the high watermark and resumes once xterm catches up", () => {
    const { out, signals } = setup();
    const term = new FakeTerm();
    out.attach(term);
    const frames = Math.ceil(FLOW_HIGH_WATERMARK / chunk.length) + 1;
    for (let i = 0; i < frames; i++) out.write(chunk);
    expect(signals).toEqual(["pause"]);
    expect(out.isPaused).toBe(true);
    term.drain();
    expect(signals).toEqual(["pause", "resume"]);
    expect(out.isPaused).toBe(false);
  });

  it("buffers frames until the terminal attaches, capped by bytes", () => {
    const { out } = setup(false);
    for (let i = 0; i < 200; i++) out.write(chunk);
    expect(out.backlog).toBeLessThanOrEqual(PENDING_OUTPUT_LIMIT);
    const term = new FakeTerm();
    out.attach(term);
    expect(term.written.length).toBe(PENDING_OUTPUT_LIMIT / chunk.length);
  });

  it("never pauses the upstream before a terminal is attached", () => {
    const { out, signals } = setup();
    for (let i = 0; i < 200; i++) out.write(chunk);
    expect(signals).toEqual([]);
    expect(out.isPaused).toBe(false);
  });

  it("keeps order when frames arrive before attach", () => {
    const { out } = setup();
    out.write("a");
    out.write("b");
    const term = new FakeTerm();
    out.attach(term);
    out.write("c");
    expect(term.written).toEqual(["a", "b", "c"]);
  });

  it("drops writes after dispose and releases a paused upstream", () => {
    const { out, signals } = setup();
    const term = new FakeTerm();
    out.attach(term);
    for (let i = 0; i < 40; i++) out.write(chunk);
    out.dispose();
    expect(signals).toEqual(["pause", "resume"]);
    out.write("late");
    expect(term.written.at(-1)).toBe(chunk);
    expect(out.backlog).toBe(0);
  });

  it("ignores callbacks from the previous session after reset", () => {
    const { out, signals } = setup();
    const term = new FakeTerm();
    out.attach(term);
    for (let i = 0; i < 40; i++) out.write(chunk);
    out.reset();
    term.drain();
    expect(signals).toEqual(["pause"]);
    expect(out.backlog).toBe(0);
  });

  it("does not consider itself paused when the signal could not be sent", () => {
    const { out } = setup(false);
    out.attach(new FakeTerm());
    for (let i = 0; i < 40; i++) out.write(chunk);
    expect(out.isPaused).toBe(false);
  });
});

describe("TerminalOutput acknowledgements", () => {
  function acking() {
    const acks: number[] = [];
    const out = new TerminalOutput(
      () => true,
      (bytes) => {
        acks.push(bytes);
        return true;
      },
    );
    const term = new FakeTerm();
    out.attach(term);
    return { out, term, acks };
  }

  it("acks the socket offset xterm has parsed, in steps", () => {
    const { out, term, acks } = acking();
    let end = 0;
    for (let i = 0; i < 3; i++) {
      end += chunk.length;
      out.write(chunk, { socket: 1, end });
    }
    expect(acks).toEqual([]);
    term.drain();
    expect(acks).toEqual([ACK_STEP, 2 * ACK_STEP, 3 * ACK_STEP]);
  });

  it("acks a small remainder once xterm is idle, and nothing tiny", () => {
    const { out, term, acks } = acking();
    out.write("$ ", { socket: 1, end: 2 });
    term.drain();
    expect(acks).toEqual([]);
    out.write("y".repeat(ACK_MIN), { socket: 1, end: 2 + ACK_MIN });
    term.drain();
    expect(acks).toEqual([2 + ACK_MIN]);
  });

  it("starts counting again on a new socket", () => {
    const { out, term, acks } = acking();
    out.write(chunk, { socket: 1, end: chunk.length });
    term.drain();
    out.write(chunk, { socket: 2, end: chunk.length });
    term.drain();
    expect(acks).toEqual([chunk.length, chunk.length]);
  });

  it("hands credit back slowly while hidden, and all of it once shown", () => {
    vi.useFakeTimers();
    try {
      const { out, term, acks } = acking();
      out.setVisible(false);
      out.write(chunk, { socket: 1, end: chunk.length });
      out.write(chunk, { socket: 1, end: 2 * chunk.length });
      term.drain();
      expect(acks).toEqual([]);
      vi.advanceTimersByTime(HIDDEN_ACK_MS);
      expect(acks).toEqual([HIDDEN_ACK_BYTES]);
      vi.advanceTimersByTime(HIDDEN_ACK_MS);
      expect(acks).toEqual([HIDDEN_ACK_BYTES, 2 * HIDDEN_ACK_BYTES]);
      out.setVisible(true);
      expect(acks.at(-1)).toBe(2 * chunk.length);
    } finally {
      vi.useRealTimers();
    }
  });

  it("keeps the offset when frames waited for the terminal", () => {
    const acks: number[] = [];
    const out = new TerminalOutput(
      () => true,
      (bytes) => {
        acks.push(bytes);
        return true;
      },
    );
    out.write(chunk, { socket: 1, end: chunk.length });
    const term = new FakeTerm();
    out.attach(term);
    term.drain();
    expect(acks).toEqual([chunk.length]);
  });

  it("retries an ack the socket could not send", () => {
    let open = false;
    const acks: number[] = [];
    const out = new TerminalOutput(
      () => true,
      (bytes) => {
        if (open) acks.push(bytes);
        return open;
      },
    );
    const term = new FakeTerm();
    out.attach(term);
    out.write(chunk, { socket: 1, end: chunk.length });
    term.drain();
    open = true;
    out.write(chunk, { socket: 1, end: 2 * chunk.length });
    term.drain();
    expect(acks).toEqual([2 * chunk.length]);
  });
});
