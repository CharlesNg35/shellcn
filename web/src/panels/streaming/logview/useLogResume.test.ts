import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { effectScope, nextTick, ref } from "vue";
import { useLogResume } from "./useLogResume";

beforeEach(() => vi.useFakeTimers());
afterEach(() => vi.useRealTimers());

function setup(enabled = true) {
  const status = ref("open");
  const closeCode = ref<number | undefined>();
  const failureStatus = ref<number | undefined>();
  const resume = vi.fn(async () => {});
  const scope = effectScope();
  const api = scope.run(() =>
    useLogResume({
      status,
      closeCode,
      failureStatus,
      enabled: () => enabled,
      resume,
    }),
  )!;
  async function end(code = 1000): Promise<void> {
    closeCode.value = code;
    status.value = "closed";
    await nextTick();
  }
  async function reopen(): Promise<void> {
    closeCode.value = undefined;
    status.value = "open";
    await nextTick();
  }
  return { status, failureStatus, resume, api, scope, end, reopen };
}

describe("useLogResume", () => {
  it("resumes a stream that ended after delivering lines, with growing backoff on drops", async () => {
    const t = setup();
    t.api.progressed();
    await t.end();
    expect(t.api.waiting.value).toBe(true);
    await vi.advanceTimersByTimeAsync(999);
    expect(t.resume).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(1);
    expect(t.resume).toHaveBeenCalledTimes(1);

    await t.reopen();
    await t.end(1006);
    await vi.advanceTimersByTimeAsync(1999);
    expect(t.resume).toHaveBeenCalledTimes(1);
    await vi.advanceTimersByTimeAsync(1);
    expect(t.resume).toHaveBeenCalledTimes(2);
  });

  it("stops when a resumed stream ends again without a new line (exited container)", async () => {
    const t = setup();
    t.api.progressed();
    for (let i = 0; i < 60; i += 1) {
      await t.end();
      await vi.advanceTimersByTimeAsync(30_000);
      await t.reopen();
    }
    expect(t.resume).toHaveBeenCalledTimes(1);
    expect(t.api.ended.value).toBe(true);
  });

  it("does not resume a stream that ended normally without ever delivering a line", async () => {
    const t = setup();
    await t.end();
    await vi.advanceTimersByTimeAsync(30_000);
    expect(t.resume).not.toHaveBeenCalled();
    expect(t.api.ended.value).toBe(true);
  });

  it("gives up after repeated drops and starts over once lines flow", async () => {
    const t = setup();
    t.api.progressed();
    for (let i = 0; i < 12; i += 1) {
      await t.end(1006);
      await vi.advanceTimersByTimeAsync(30_000);
      await t.reopen();
    }
    expect(t.resume).toHaveBeenCalledTimes(8);
    expect(t.api.exhausted.value).toBe(true);

    t.api.progressed();
    await t.end(1006);
    await vi.advanceTimersByTimeAsync(1000);
    expect(t.resume).toHaveBeenCalledTimes(9);
  });

  it("never retries a failure that would repeat", async () => {
    const t = setup();
    t.api.progressed();
    await t.end(4400);
    await vi.advanceTimersByTimeAsync(30_000);
    expect(t.resume).not.toHaveBeenCalled();

    const u = setup();
    u.api.progressed();
    u.failureStatus.value = 403;
    u.status.value = "error";
    await nextTick();
    await vi.advanceTimersByTimeAsync(30_000);
    expect(u.resume).not.toHaveBeenCalled();
  });

  it("does nothing when disabled and cancels on dispose", async () => {
    const off = setup(false);
    off.api.progressed();
    await off.end();
    await vi.advanceTimersByTimeAsync(5000);
    expect(off.resume).not.toHaveBeenCalled();

    const on = setup();
    on.api.progressed();
    await on.end();
    on.scope.stop();
    await vi.advanceTimersByTimeAsync(5000);
    expect(on.resume).not.toHaveBeenCalled();
  });
});
