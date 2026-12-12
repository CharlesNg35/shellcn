import { afterEach, describe, expect, it, vi } from "vitest";
import { effectScope } from "vue";
import { useHttpExecutor } from "./useHttpExecutor";
import type { HTTPResponse } from "./httpRequestModel";

function deferred() {
  let resolve!: (value: HTTPResponse) => void;
  const promise = new Promise<HTTPResponse>((r) => {
    resolve = r;
  });
  return { promise, resolve };
}

function setup(timeoutMs?: number) {
  const scope = effectScope();
  const executor = scope.run(() => useHttpExecutor(timeoutMs))!;
  return { executor, scope };
}

afterEach(() => {
  vi.useRealTimers();
});

describe("useHttpExecutor", () => {
  it("stores the response of a completed request", async () => {
    const { executor } = setup();
    await expect(executor.send(async () => ({ status: 204 }))).resolves.toBe(
      "ok",
    );
    expect(executor.result.value?.response.status).toBe(204);
    expect(executor.loading.value).toBe(false);
  });

  it("never lets a superseded response land", async () => {
    const { executor } = setup();
    const slow = deferred();
    const signals: AbortSignal[] = [];
    const first = executor.send((signal) => {
      signals.push(signal);
      return slow.promise;
    });
    const second = executor.send(async () => ({ status: 201 }));
    slow.resolve({ status: 500 });
    expect(await first).toBe("stale");
    expect(await second).toBe("ok");
    expect(signals[0].aborted).toBe(true);
    expect(executor.result.value?.response.status).toBe(201);
  });

  it("cancels an in-flight request without reporting an error", async () => {
    const { executor } = setup();
    const slow = deferred();
    let signal: AbortSignal | undefined;
    const pending = executor.send((s) => {
      signal = s;
      return slow.promise;
    });
    executor.cancel();
    expect(signal?.aborted).toBe(true);
    expect(executor.loading.value).toBe(false);
    expect(executor.cancelled.value).toBe(true);
    slow.resolve({ status: 200 });
    expect(await pending).toBe("stale");
    expect(executor.result.value).toBeNull();
    expect(executor.error.value).toBeNull();
  });

  it("times out a request that never settles, even if it ignores the signal", async () => {
    vi.useFakeTimers();
    const { executor } = setup(1000);
    const pending = executor.send(() => new Promise<HTTPResponse>(() => {}));
    await vi.advanceTimersByTimeAsync(1000);
    expect(await pending).toBe("error");
    expect(executor.error.value).toBe("Request timed out after 1 s.");
    expect(executor.loading.value).toBe(false);
  });

  it("surfaces runner errors", async () => {
    const { executor } = setup();
    const outcome = await executor.send(async () => {
      throw new Error("bad gateway");
    });
    expect(outcome).toBe("error");
    expect(executor.error.value).toBe("bad gateway");
  });

  it("aborts the in-flight request when the scope is disposed", () => {
    const { executor, scope } = setup();
    let signal: AbortSignal | undefined;
    void executor.send((s) => {
      signal = s;
      return new Promise<HTTPResponse>(() => {});
    });
    scope.stop();
    expect(signal?.aborted).toBe(true);
  });
});
