import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { probeRegex, RegexVerdict, type ProbeWorker } from "./regexProbe";
import { scanLines } from "./regexScan";

function fakeWorker(reply: "done" | "error" | "hang") {
  const worker: ProbeWorker & { terminated: boolean; posted: unknown[] } = {
    onmessage: null,
    onerror: null,
    terminated: false,
    posted: [],
    postMessage(message) {
      this.posted.push(message);
      if (reply === "done") {
        queueMicrotask(() =>
          this.onmessage?.({ data: "done" } as MessageEvent),
        );
      }
      if (reply === "error")
        queueMicrotask(() => this.onerror?.(new Event("error") as ErrorEvent));
    },
    terminate() {
      this.terminated = true;
    },
  };
  return worker;
}

const scan = { pattern: "a+", flags: "gi", lines: ["aaa"] };

beforeEach(() => vi.useFakeTimers());
afterEach(() => vi.useRealTimers());

describe("regex probe", () => {
  it("passes a pattern whose scan finishes in time", async () => {
    const worker = fakeWorker("done");
    await expect(probeRegex(scan, 500, () => worker)).resolves.toBe(
      RegexVerdict.Ok,
    );
    expect(worker.posted).toEqual([scan]);
    expect(worker.terminated).toBe(true);
  });

  it("kills the scan and rejects the pattern once it overruns the budget", async () => {
    const worker = fakeWorker("hang");
    const verdict = probeRegex(scan, 500, () => worker);
    await vi.advanceTimersByTimeAsync(500);
    await expect(verdict).resolves.toBe(RegexVerdict.Slow);
    expect(worker.terminated).toBe(true);
  });

  it("keeps search working when no worker can run", async () => {
    await expect(probeRegex(scan, 500, () => null)).resolves.toBe(
      RegexVerdict.Ok,
    );
    await expect(
      probeRegex(scan, 500, () => fakeWorker("error")),
    ).resolves.toBe(RegexVerdict.Ok);
  });

  it("kills the scan at once when a newer search supersedes it", async () => {
    const worker = fakeWorker("hang");
    const controller = new AbortController();
    const verdict = probeRegex(scan, 500, () => worker, controller.signal);
    controller.abort();
    await expect(verdict).resolves.toBe(RegexVerdict.Cancelled);
    expect(worker.terminated).toBe(true);
  });

  it("scans every match and steps past empty ones", () => {
    expect(scanLines({ pattern: "x*", flags: "g", lines: ["axxb", ""] })).toBe(
      5,
    );
    expect(scanLines({ pattern: "A", flags: "i", lines: ["aAa"] })).toBe(3);
  });
});
