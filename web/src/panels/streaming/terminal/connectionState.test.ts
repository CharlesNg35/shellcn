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

  it("says a stream that never opened could not connect", () => {
    for (const status of ["closed", "error"] as const) {
      expect(
        connectionState({
          ...base,
          status,
          closeCode: 1011,
          neverConnected: true,
        }).label,
      ).toBe("Couldn't connect");
    }
    expect(
      connectionState({
        ...base,
        status: "closed",
        phase: "exhausted",
        neverConnected: true,
      }).label,
    ).toBe("Couldn't connect");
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

  it("announces phase changes, never the per-second countdown", () => {
    const waiting = {
      ...base,
      status: "closed" as const,
      phase: "waiting" as const,
    };
    const at4 = connectionState({ ...waiting, secondsLeft: 4 });
    const at3 = connectionState({ ...waiting, secondsLeft: 3 });
    expect(at4.label).not.toBe(at3.label);
    expect(at4.announcement).toBe(at3.announcement);
    expect(at4.announcement).not.toMatch(/\d/);
    expect(connectionState(base).announcement).toBe("Connected");
  });

  it("marks a stream the server refused for good as final", () => {
    const refused = connectionState({
      ...base,
      status: "closed",
      closeCode: 4403,
    });
    expect(refused).toMatchObject({ label: "Disconnected", final: true });
    // An ended sign-in is final too: reconnecting would only mint a 401.
    expect(
      connectionState({ ...base, status: "closed", closeCode: 4401 }).final,
    ).toBe(true);
    expect(
      connectionState({ ...base, status: "closed", closeCode: 1011 }).final,
    ).toBe(false);
  });
});
