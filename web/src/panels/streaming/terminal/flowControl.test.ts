import { describe, expect, it } from "vitest";
import {
  FLOW_HIGH_WATERMARK,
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
