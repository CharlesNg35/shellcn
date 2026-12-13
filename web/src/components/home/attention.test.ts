import { describe, expect, it } from "vitest";
import { ConnLiveState } from "@/stores/connectionStatus";
import { ConnectionStatus, type ConnectionSummary } from "@/types/projection";
import { attentionOf } from "./attention";

const conn = (over: Partial<ConnectionSummary>) =>
  ({ id: "c", name: "c", protocol: "p", ...over }) as ConnectionSummary;

describe("attentionOf", () => {
  it("names an offline agent, whatever the recorded health", () => {
    expect(
      attentionOf(
        conn({ status: ConnectionStatus.Offline, health: "ok" }),
        undefined,
      )?.reason,
    ).toBe("Agent offline");
  });

  it("reads a changed identity from this tab's trust challenge", () => {
    const a = attentionOf(conn({}), {
      state: ConnLiveState.Error,
      cause: "untrusted",
      trust: { field: "pin", value: "x", kind: "host key", mismatch: true },
    });
    expect(a).toEqual({ reason: "Server identity changed", severity: 0 });
  });

  it("clears a recorded failure once this tab is connected", () => {
    expect(
      attentionOf(conn({ health: "error", healthCause: "auth" }), {
        state: ConnLiveState.Connected,
      }),
    ).toBeNull();
  });
});
