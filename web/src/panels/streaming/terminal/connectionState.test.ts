import { describe, expect, it } from "vitest";
import { connectionState, type ConnectionInput } from "./connectionState";

const base: ConnectionInput = {
  status: "open",
  phase: "idle",
  secondsLeft: 0,
  online: true,
};

describe("connectionState", () => {
  it("is quiet while connected or connecting", () => {
    expect(connectionState(base)).toMatchObject({
      label: "Connected",
      blocking: false,
    });
    expect(connectionState({ ...base, status: "connecting" })).toMatchObject({
      label: "Connecting…",
      blocking: false,
    });
  });

  it("tells an ended session from a dropped one", () => {
    expect(
      connectionState({ ...base, status: "closed", closeCode: 1000 }).label,
    ).toBe("Session ended");
    expect(
      connectionState({ ...base, status: "closed", closeCode: 1011 }).label,
    ).toBe("Disconnected");
    expect(connectionState({ ...base, status: "error" }).label).toBe(
      "Connection lost",
    );
  });

  it("shows the retry countdown and the offline wait", () => {
    const waiting = {
      ...base,
      status: "closed" as const,
      phase: "waiting" as const,
    };
    expect(connectionState({ ...waiting, secondsLeft: 4 })).toMatchObject({
      label: "Reconnecting in 4s",
      tone: "pending",
      blocking: true,
    });
    expect(connectionState({ ...waiting, online: false }).label).toBe(
      "Offline — waiting for network",
    );
    expect(
      connectionState({ ...base, status: "closed", phase: "exhausted" }).tone,
    ).toBe("down");
  });
});
