import { beforeEach, describe, expect, it } from "vitest";
import { createPinia, setActivePinia } from "pinia";
import {
  clearStoredScope,
  SCOPE_STORAGE_PREFIX,
  useScopeStore,
} from "./scope";
import { useStreamChannelsStore, type SocketLike } from "./streamChannels";

class FakeSocket implements SocketLike {
  closed = false;
  readyState = 1;
  send(): void {}
  close(): void {
    this.closed = true;
  }
  addEventListener(): void {}
}

beforeEach(() => {
  setActivePinia(createPinia());
});

describe("scope store", () => {
  it("closes connection stream channels when a declared scope changes", () => {
    const scope = useScopeStore();
    const streams = useStreamChannelsStore();
    const db0 = new FakeSocket();
    const allScope = new FakeSocket();
    const other = new FakeSocket();

    streams.ensure("conn:redis.terminal:database=0", () => db0);
    streams.ensure("conn:kubernetes.cluster.shell:", () => allScope);
    streams.ensure("other:redis.terminal:database=0", () => other);

    scope.configure("conn", [{ param: "database" }]);
    scope.set("conn", "database", "0");

    expect(db0.closed).toBe(true);
    expect(allScope.closed).toBe(true);
    expect(other.closed).toBe(false);
  });

  it("does not close streams for undeclared or unchanged scope values", () => {
    const scope = useScopeStore();
    const streams = useStreamChannelsStore();
    const socket = new FakeSocket();

    streams.ensure("conn:redis.terminal:database=0", () => socket);
    scope.set("conn", "database", "0");
    expect(socket.closed).toBe(false);

    scope.configure("conn", [{ param: "database" }]);
    scope.set("conn", "database", "0");
    socket.closed = false;
    scope.set("conn", "database", "0");

    expect(socket.closed).toBe(false);
  });
});

describe("scope persistence", () => {
  beforeEach(() => localStorage.clear());

  it("restores a declared scope after a reload and forgets cleared values", () => {
    const first = useScopeStore();
    first.configure("conn", [{ param: "namespace" }]);
    first.set("conn", "namespace", "live");

    setActivePinia(createPinia());
    const reloaded = useScopeStore();
    expect(reloaded.params("conn")).toEqual({});
    reloaded.configure("conn", []);
    expect(reloaded.params("conn")).toEqual({});
    reloaded.configure("conn", [{ param: "namespace" }, { param: "other" }]);
    expect(reloaded.params("conn")).toEqual({ namespace: "live" });

    reloaded.set("conn", "namespace", "");
    setActivePinia(createPinia());
    const again = useScopeStore();
    again.configure("conn", [{ param: "namespace" }]);
    expect(again.params("conn")).toEqual({});
  });

  it("keeps connections apart and clears storage on reset and delete", () => {
    const scope = useScopeStore();
    scope.configure("a", [{ param: "namespace" }]);
    scope.configure("b", [{ param: "namespace" }]);
    scope.set("a", "namespace", "one");
    scope.set("b", "namespace", "two");
    clearStoredScope("a");
    expect(localStorage.getItem(`${SCOPE_STORAGE_PREFIX}a`)).toBeNull();
    expect(localStorage.getItem(`${SCOPE_STORAGE_PREFIX}b`)).not.toBeNull();
    scope.reset();
    expect(localStorage.getItem(`${SCOPE_STORAGE_PREFIX}b`)).toBeNull();
  });
});
