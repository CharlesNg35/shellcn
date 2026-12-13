import { describe, expect, it } from "vitest";
import {
  channelStatus,
  desktopNotice,
  noticeActionLabel,
  statusLabel,
  type DesktopStateInput,
} from "./desktopState";

function input(over: Partial<DesktopStateInput>): DesktopStateInput {
  return {
    status: "ready",
    phase: "idle",
    attempt: 0,
    secondsLeft: 0,
    online: true,
    error: null,
    ...over,
  };
}

describe("desktop channel status", () => {
  it("retries network drops, restarts and upstream failures but not a normal end", () => {
    expect(channelStatus("connection-lost", 1006)).toEqual({
      status: "closed",
      closeCode: 1006,
    });
    expect(channelStatus("disconnected", 1011).status).toBe("error");
    expect(channelStatus("disconnected", 1000)).toEqual({
      status: "closed",
      closeCode: 1000,
    });
    expect(channelStatus("ready", 1006).status).toBe("open");
  });

  it("never retries states that need the user", () => {
    for (const s of [
      "auth-failed",
      "credentials-required",
      "evicted",
      "recording-unsupported",
      "recording-failed",
      "missing-route",
    ] as const) {
      expect(channelStatus(s, 1006)).toEqual({
        status: "closed",
        closeCode: undefined,
      });
    }
  });
});

describe("desktop notice", () => {
  it("is hidden while live or on the first connect", () => {
    expect(desktopNotice(input({}))).toBeNull();
    expect(desktopNotice(input({ status: "connecting" }))).toBeNull();
  });

  it("counts down while waiting to reconnect and offers to stop", () => {
    const n = desktopNotice(
      input({ status: "connection-lost", phase: "waiting", secondsLeft: 4 }),
    );
    expect(n).toMatchObject({
      title: "Connection lost",
      detail: "Reconnecting in 4s.",
      action: "waiting",
    });
  });

  it("waits for the network while offline", () => {
    expect(
      desktopNotice(
        input({ status: "connection-lost", phase: "waiting", online: false }),
      )?.title,
    ).toBe("You are offline");
  });

  it("shows progress during an attempt and gives up after the last one", () => {
    expect(
      desktopNotice(
        input({ status: "connecting", phase: "reconnecting", attempt: 2 }),
      ),
    ).toMatchObject({ title: "Reconnecting…", busy: true, action: "none" });
    expect(
      desktopNotice(
        input({ status: "error", phase: "exhausted", error: "boom" }),
      ),
    ).toMatchObject({ title: "Connection lost", action: "reconnect" });
  });

  it("explains a session the remote ended, with the server's reason", () => {
    expect(
      desktopNotice(input({ status: "disconnected", error: "logged off" })),
    ).toMatchObject({
      title: "Session ended",
      detail: "logged off",
      tone: "info",
    });
  });

  it("says how long an ended session lasted", () => {
    const lastedMs = (12 * 60 + 3) * 1000;
    expect(
      desktopNotice(input({ status: "disconnected", lastedMs }))?.detail,
    ).toBe("The remote desktop closed the session. Connected for 12m 3s.");
    expect(
      desktopNotice(input({ status: "connection-lost", lastedMs }))?.detail,
    ).toBe("Connected for 12m 3s.");
    expect(
      desktopNotice(input({ status: "evicted", lastedMs }))?.detail,
    ).toContain("Connected for 12m 3s.");
    expect(desktopNotice(input({ status: "disconnected" }))?.detail).toBe(
      "The remote desktop closed the session.",
    );
  });

  it("offers no reconnect where it cannot help", () => {
    expect(
      desktopNotice(input({ status: "credentials-required" }))?.action,
    ).toBe("none");
    expect(
      desktopNotice(input({ status: "recording-unsupported" }))?.action,
    ).toBe("none");
  });
});

describe("desktop toolbar status", () => {
  it("names each phase", () => {
    expect(statusLabel(input({}))).toEqual({ label: "Connected", tone: "ok" });
    expect(statusLabel(input({ status: "connecting" })).label).toBe(
      "Connecting…",
    );
    expect(
      statusLabel(
        input({ status: "connection-lost", phase: "waiting", secondsLeft: 3 }),
      ).label,
    ).toBe("Reconnecting in 3s");
    expect(statusLabel(input({ status: "evicted" })).tone).toBe("info");
  });

  it("offers no Reconnect once the server refused the stream for good", () => {
    const lost = desktopNotice(input({ status: "disconnected" }));
    expect(noticeActionLabel(lost, 1006)).toBe("Reconnect");
    expect(noticeActionLabel(lost, 4403)).toBeUndefined();
  });
});
