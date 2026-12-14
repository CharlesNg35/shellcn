import { describe, expect, it, vi } from "vitest";
import { effectScope, ref } from "vue";

const hoisted = vi.hoisted(() => ({
  captured: null as null | ((ev: unknown) => void),
  ended: null as null | ((reason: string) => void),
  opened: 0,
  stop: vi.fn(),
}));

vi.mock("@/api/dataSource", () => ({
  watch: (
    _conn: string,
    _ds: unknown,
    _ctx: unknown,
    onEvent: (ev: unknown) => void,
    opts?: { onEnded?: (reason: string) => void },
  ) => {
    hoisted.captured = onEvent;
    hoisted.ended = opts?.onEnded ?? null;
    hoisted.opened += 1;
    return hoisted.stop;
  },
}));

import { useLiveObject } from "./useLiveObject";

const ds = { routeId: "x.watch", method: "WS" } as never;
const fire = (ev: unknown): void => hoisted.captured?.(ev);

function inScope<T>(fn: () => T): { value: T; stop: () => void } {
  const scope = effectScope();
  const value = scope.run(fn) as T;
  return { value, stop: () => scope.stop() };
}

describe("useLiveObject", () => {
  it("says when live updates ended, and Reconnect reloads and resubscribes", async () => {
    const loader = vi.fn(async () => "doc");
    const { value: lo } = inScope(() =>
      useLiveObject<string>("c1", ds, {}, loader, { initialValue: () => "" }),
    );
    const opened = hoisted.opened;
    expect(lo.watchEnded.value).toBeNull();

    hoisted.ended?.("access revoked");
    expect(lo.watchEnded.value).toBe("access revoked");

    lo.reconnect();
    expect(lo.watchEnded.value).toBeNull();
    expect(hoisted.opened).toBe(opened + 1);
    expect(loader).toHaveBeenCalled();
  });

  it("live-updates when the accept guard allows (clean)", async () => {
    hoisted.captured = null;
    const { value: lo } = inScope(() =>
      useLiveObject<string>("c1", ds, {}, async () => "initial", {
        initialValue: () => "",
      }),
    );
    await lo.load();
    expect(lo.data.value).toBe("initial");

    fire({ type: "modified", resource: "v2" });
    expect(lo.data.value).toBe("v2");
    expect(lo.externalChanged.value).toBe(false);
  });

  it("stashes updates when dirty, then applies on demand", async () => {
    hoisted.captured = null;
    const dirty = ref(false);
    const { value: lo } = inScope(() =>
      useLiveObject<string>("c1", ds, {}, async () => "initial", {
        initialValue: () => "",
        accept: () => !dirty.value,
      }),
    );
    await lo.load();

    dirty.value = true;
    fire({ type: "modified", resource: "server-v3" });
    expect(lo.data.value).toBe("initial"); // not clobbered
    expect(lo.externalChanged.value).toBe(true);

    lo.applyPending();
    expect(lo.data.value).toBe("server-v3");
    expect(lo.externalChanged.value).toBe(false);
  });

  it("flags deletion", async () => {
    hoisted.captured = null;
    const { value: lo } = inScope(() =>
      useLiveObject<string>("c1", ds, {}, async () => "initial", {
        initialValue: () => "",
      }),
    );
    await lo.load();
    fire({ type: "deleted", resource: undefined });
    expect(lo.deleted.value).toBe(true);
  });

  it("unsubscribes when the scope is disposed", () => {
    hoisted.stop.mockClear();
    const { stop } = inScope(() =>
      useLiveObject<string>("c1", ds, {}, async () => "", {
        initialValue: () => "",
      }),
    );
    stop();
    expect(hoisted.stop).toHaveBeenCalled();
  });

  it("does not subscribe without a watch source", () => {
    hoisted.captured = null;
    inScope(() =>
      useLiveObject<string>("c1", undefined, {}, async () => "", {
        initialValue: () => "",
      }),
    );
    expect(hoisted.captured).toBeNull();
  });
});
