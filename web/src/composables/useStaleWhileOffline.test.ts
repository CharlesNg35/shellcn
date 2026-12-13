import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createPinia, setActivePinia } from "pinia";
import { effectScope, nextTick } from "vue";
import { useConnectionsStore } from "@/stores/connections";
import { ConnectionStatus, type ConnectionSummary } from "@/types/projection";
import { useStaleWhileOffline } from "./useStaleWhileOffline";

const summary = (status?: ConnectionStatus) =>
  ({
    id: "c1",
    name: "box",
    protocol: "ssh",
    transport: "agent",
    status,
  }) as ConnectionSummary;

describe("useStaleWhileOffline", () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(new Date("2026-12-13T10:00:00Z"));
  });
  afterEach(() => vi.useRealTimers());

  function setup() {
    const scope = effectScope();
    const result = scope.run(() => useStaleWhileOffline("c1"))!;
    return { ...result, stop: () => scope.stop() };
  }

  it("is live while the agent is reachable", () => {
    useConnectionsStore().connections = [summary()];
    const s = setup();
    s.markSeen();
    expect(s.stale.value).toBe(false);
    expect(s.caption.value).toBeUndefined();
    s.stop();
  });

  it("says how long ago the last value arrived once the agent is offline", async () => {
    const conns = useConnectionsStore();
    conns.connections = [summary()];
    const s = setup();
    s.markSeen();
    vi.setSystemTime(new Date("2026-12-13T10:05:00Z"));
    conns.connections = [summary(ConnectionStatus.Offline)];
    await nextTick();
    expect(s.stale.value).toBe(true);
    expect(s.caption.value).toBe("Last seen 5 minutes ago");
    s.stop();
  });

  it("shows a dash when nothing was ever received", () => {
    useConnectionsStore().connections = [summary(ConnectionStatus.Offline)];
    const s = setup();
    expect(s.caption.value).toBe("Last seen —");
    s.stop();
  });
});
