import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { effectScope, nextTick, ref } from "vue";
import type { ChannelStatus } from "@/stores/streamChannels";
import {
  isRetryableDrop,
  reconnectDelay,
  RECONNECT_MAX_ATTEMPTS,
  RECONNECT_MAX_MS,
  useAutoReconnect,
} from "./useAutoReconnect";

function harness() {
  const status = ref<ChannelStatus>("connecting");
  const closeCode = ref<number | undefined>(undefined);
  const failureStatus = ref<number | undefined>(undefined);
  const busy = ref(false);
  const reconnect = vi.fn(async () => {
    status.value = "connecting";
  });
  const scope = effectScope();
  const api = scope.run(() =>
    useAutoReconnect({ status, closeCode, failureStatus, busy, reconnect }),
  )!;
  return { status, closeCode, failureStatus, busy, reconnect, api, scope };
}

async function drop(
  h: ReturnType<typeof harness>,
  code: number | undefined,
): Promise<void> {
  h.closeCode.value = code;
  h.status.value = "closed";
  await nextTick();
}

beforeEach(() => {
  vi.useFakeTimers();
  vi.spyOn(Math, "random").mockReturnValue(0.5);
});
afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

describe("reconnect policy", () => {
  it("backs off exponentially up to the cap", () => {
    expect(reconnectDelay(0, () => 0.5)).toBe(1000);
    expect(reconnectDelay(3, () => 0.5)).toBe(8000);
    expect(reconnectDelay(10, () => 0.5)).toBe(RECONNECT_MAX_MS);
  });

  it("retries network drops but not a normal exit or a server error", () => {
    expect(isRetryableDrop("closed", 1006)).toBe(true);
    expect(isRetryableDrop("error", undefined)).toBe(true);
    expect(isRetryableDrop("closed", 1000)).toBe(false);
    expect(isRetryableDrop("closed", 1011)).toBe(false);
    expect(isRetryableDrop("closed", undefined)).toBe(false);
  });

  it("gives up on ticket failures that a retry cannot fix", () => {
    for (const http of [400, 401, 403, 404, 422]) {
      expect(isRetryableDrop("error", undefined, http)).toBe(false);
    }
    for (const http of [0, 408, 429, 502, 503]) {
      expect(isRetryableDrop("error", undefined, http)).toBe(true);
    }
  });
});

describe("useAutoReconnect", () => {
  it("reconnects after an abnormal drop with a countdown", async () => {
    const h = harness();
    h.status.value = "open";
    await nextTick();
    await drop(h, 1006);
    expect(h.api.phase.value).toBe("waiting");
    expect(h.api.secondsLeft.value).toBe(1);
    await vi.advanceTimersByTimeAsync(1000);
    expect(h.reconnect).toHaveBeenCalledTimes(1);
    h.status.value = "open";
    await nextTick();
    expect(h.api.phase.value).toBe("idle");
    expect(h.api.attempt.value).toBe(0);
    h.scope.stop();
  });

  it("does not reconnect after the user exits the shell", async () => {
    const h = harness();
    h.status.value = "open";
    await nextTick();
    await drop(h, 1000);
    await vi.advanceTimersByTimeAsync(60_000);
    expect(h.reconnect).not.toHaveBeenCalled();
    expect(h.api.phase.value).toBe("idle");
    h.scope.stop();
  });

  it("does not loop on a stream that never opened", async () => {
    const h = harness();
    await drop(h, 1006);
    await vi.advanceTimersByTimeAsync(60_000);
    expect(h.reconnect).not.toHaveBeenCalled();
    h.scope.stop();
  });

  it("keeps backing off while attempts fail, then gives up", async () => {
    const h = harness();
    h.reconnect.mockImplementation(async () => {
      h.closeCode.value = 1011;
      h.status.value = "error";
    });
    h.status.value = "open";
    await nextTick();
    await drop(h, 1006);
    await vi.advanceTimersByTimeAsync(10 * RECONNECT_MAX_MS);
    expect(h.reconnect).toHaveBeenCalledTimes(RECONNECT_MAX_ATTEMPTS);
    expect(h.api.phase.value).toBe("exhausted");
    h.scope.stop();
  });

  it("stops its timers when the scope is disposed", async () => {
    const h = harness();
    h.status.value = "open";
    await nextTick();
    await drop(h, 1006);
    h.scope.stop();
    await vi.advanceTimersByTimeAsync(60_000);
    expect(h.reconnect).not.toHaveBeenCalled();
  });
});

describe("useAutoReconnect final failures", () => {
  it("stops retrying when the ticket is refused", async () => {
    const h = harness();
    h.status.value = "open";
    await nextTick();
    await drop(h, 1006);
    h.reconnect.mockImplementationOnce(async () => {
      h.failureStatus.value = 403;
      h.status.value = "error";
    });
    await vi.advanceTimersByTimeAsync(1000);
    await nextTick();
    expect(h.reconnect).toHaveBeenCalledTimes(1);
    expect(h.api.phase.value).toBe("idle");
    expect(h.api.secondsLeft.value).toBe(0);
    await vi.advanceTimersByTimeAsync(60_000);
    expect(h.reconnect).toHaveBeenCalledTimes(1);
    h.scope.stop();
  });

  it("shows no countdown while the user's own reconnect is in flight", async () => {
    const h = harness();
    h.status.value = "open";
    await nextTick();
    h.busy.value = true;
    h.status.value = "error";
    await nextTick();
    expect(h.api.phase.value).toBe("idle");
    h.status.value = "connecting";
    await nextTick();
    h.busy.value = false;
    await nextTick();
    expect(h.api.phase.value).toBe("idle");
    expect(h.reconnect).not.toHaveBeenCalled();
    h.scope.stop();
  });
});
