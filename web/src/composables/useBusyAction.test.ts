import { describe, expect, it } from "vitest";
import { useBusyAction } from "./useBusyAction";

function deferred() {
  let resolve!: () => void;
  let reject!: (e: Error) => void;
  const promise = new Promise<void>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

describe("useBusyAction", () => {
  it("is busy while the action runs and passes its arguments", async () => {
    const step = deferred();
    const seen: number[] = [];
    const { busy, run } = useBusyAction(async (n: number) => {
      seen.push(n);
      await step.promise;
    });
    expect(busy.value).toBe(false);
    const done = run(3);
    expect(busy.value).toBe(true);
    step.resolve();
    await done;
    expect(busy.value).toBe(false);
    expect(seen).toEqual([3]);
  });

  it("stays busy until the latest run ends", async () => {
    const first = deferred();
    const second = deferred();
    const steps = [first, second];
    const { busy, run } = useBusyAction(() => steps.shift()!.promise);
    const a = run();
    const b = run();
    first.resolve();
    await a;
    expect(busy.value).toBe(true);
    second.resolve();
    await b;
    expect(busy.value).toBe(false);
  });

  it("rethrows a failure and clears the flag", async () => {
    const { busy, run } = useBusyAction(async () => {
      throw new Error("gone");
    });
    await expect(run()).rejects.toThrow("gone");
    expect(busy.value).toBe(false);
  });

  it("clears the flag when the action throws before returning a promise", async () => {
    const { busy, run } = useBusyAction((): Promise<void> => {
      throw new Error("sync");
    });
    await expect(run()).rejects.toThrow("sync");
    expect(busy.value).toBe(false);
  });
});
