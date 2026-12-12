import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { effectScope, nextTick, ref } from "vue";
import { useLogResume } from "./useLogResume";

beforeEach(() => vi.useFakeTimers());
afterEach(() => vi.useRealTimers());

function setup(enabled = true) {
  const status = ref("open");
  const resume = vi.fn(async () => {});
  const scope = effectScope();
  const api = scope.run(() =>
    useLogResume({ status, enabled: () => enabled, resume }),
  )!;
  return { status, resume, api, scope };
}

async function end(status: { value: string }): Promise<void> {
  status.value = "closed";
  await nextTick();
}

describe("useLogResume", () => {
  it("resumes an ended stream with growing backoff", async () => {
    const { status, resume, api } = setup();
    await end(status);
    expect(api.waiting.value).toBe(true);
    await vi.advanceTimersByTimeAsync(999);
    expect(resume).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(1);
    expect(resume).toHaveBeenCalledTimes(1);

    status.value = "open";
    await nextTick();
    await end(status);
    await vi.advanceTimersByTimeAsync(1999);
    expect(resume).toHaveBeenCalledTimes(1);
    await vi.advanceTimersByTimeAsync(1);
    expect(resume).toHaveBeenCalledTimes(2);
  });

  it("gives up on a source that stays down and starts over once lines flow", async () => {
    const { status, resume, api } = setup();
    for (let i = 0; i < 10; i += 1) {
      await end(status);
      await vi.advanceTimersByTimeAsync(30_000);
      status.value = "open";
      await nextTick();
    }
    expect(resume).toHaveBeenCalledTimes(8);
    expect(api.exhausted.value).toBe(true);

    api.progressed();
    await end(status);
    await vi.advanceTimersByTimeAsync(1000);
    expect(resume).toHaveBeenCalledTimes(9);
  });

  it("does nothing when disabled and cancels on dispose", async () => {
    const off = setup(false);
    await end(off.status);
    await vi.advanceTimersByTimeAsync(5000);
    expect(off.resume).not.toHaveBeenCalled();

    const on = setup();
    await end(on.status);
    on.scope.stop();
    await vi.advanceTimersByTimeAsync(5000);
    expect(on.resume).not.toHaveBeenCalled();
  });
});
