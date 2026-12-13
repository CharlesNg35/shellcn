import { ref } from "vue";
import { createPinia, setActivePinia } from "pinia";
import { beforeEach, describe, expect, it } from "vitest";
import { useConnectionStatusStore } from "../stores/connectionStatus";
import { useWorkspaceStore } from "../stores/workspace";
import { ConnectionStatus, type ConnectionSummary } from "../types/projection";
import { PresenceState, useConnectionPresence } from "./useConnectionPresence";

function summary(status?: string): ConnectionSummary {
  return {
    id: "c1",
    name: "box",
    protocol: "ssh",
    transport: "agent",
    status,
  } as ConnectionSummary;
}

beforeEach(() => setActivePinia(createPinia()));

describe("useConnectionPresence", () => {
  it("reads a live session whose agent went down as offline, not connected", () => {
    const conn = ref(summary());
    useWorkspaceStore().setConnected("c1", true);
    useConnectionStatusStore().connected("c1");
    const presence = useConnectionPresence(conn);
    expect(presence.state.value).toBe(PresenceState.Connected);
    expect(presence.dotClass.value).toContain("emerald");

    conn.value = summary(ConnectionStatus.Offline);
    expect(presence.state.value).toBe(PresenceState.Offline);
    expect(presence.dotClass.value).toContain("rose");
    expect(presence.label.value).toBe("Agent offline");
  });

  it("names the failure of a session in error", () => {
    useWorkspaceStore().setConnected("c1", true);
    useConnectionStatusStore().failed("c1", "dial tcp: refused", {
      cause: "refused",
    });
    const presence = useConnectionPresence(() => summary());
    expect(presence.state.value).toBe(PresenceState.Error);
    expect(presence.label.value).toBe("Connection refused");
  });
});
