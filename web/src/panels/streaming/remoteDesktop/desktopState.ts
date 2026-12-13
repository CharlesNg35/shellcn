import { isFinalCloseCode } from "@/composables/streamFailure";
import type { ChannelStatus } from "@/stores/streamChannels";
import { formatDurationMs } from "@/lib/format";
import {
  RECONNECT_MAX_ATTEMPTS,
  type ReconnectPhase,
} from "../terminal/useAutoReconnect";

// Panel states beyond the engine's own: policy blocks and eviction.
export type DesktopStatus =
  | "connecting"
  | "ready"
  | "disconnected"
  | "connection-lost"
  | "auth-failed"
  | "credentials-required"
  | "error"
  | "evicted"
  | "missing-route"
  | "recording-unsupported"
  | "recording-failed";

// A server-side stream failure (1011) is worth retrying: the target may be
// rebooting. A normal close (1000) means the remote ended the session.
const UPSTREAM_FAILURE = 1011;

// channelStatus maps a desktop state onto the generic stream status the
// auto-reconnect policy understands. States that need the user (credentials,
// policy, eviction) map to a close with no code, which is never retried.
export function channelStatus(
  status: DesktopStatus,
  closeCode: number | undefined,
): { status: ChannelStatus; closeCode: number | undefined } {
  switch (status) {
    case "ready":
      return { status: "open", closeCode: undefined };
    case "connecting":
      return { status: "connecting", closeCode: undefined };
    case "error":
      return { status: "error", closeCode: undefined };
    case "connection-lost":
    case "disconnected":
      return closeCode === UPSTREAM_FAILURE
        ? { status: "error", closeCode }
        : { status: "closed", closeCode };
    default:
      return { status: "closed", closeCode: undefined };
  }
}

export type Tone = "ok" | "pending" | "info" | "down";

export interface DesktopNotice {
  title: string;
  detail?: string;
  tone: Tone;
  // reconnect: offer Reconnect; waiting: Reconnect now + Stop retrying.
  action: "none" | "reconnect" | "waiting";
  actionLabel?: string;
  busy?: boolean;
}

export interface DesktopStateInput {
  status: DesktopStatus;
  phase: ReconnectPhase;
  attempt: number;
  secondsLeft: number;
  online: boolean;
  error: string | null;
  // How long the last session was on screen, once it has ended.
  lastedMs?: number;
}

function withDuration(
  detail: string | undefined,
  lastedMs: number | undefined,
): string | undefined {
  if (lastedMs === undefined) return detail;
  const lasted =
    lastedMs < 1000
      ? "Connected for under a second."
      : `Connected for ${formatDurationMs(lastedMs)}.`;
  if (!detail) return lasted;
  return /[.!?…]$/.test(detail.trimEnd())
    ? `${detail.trimEnd()} ${lasted}`
    : `${detail.trimEnd()}. ${lasted}`;
}

// The notice shown over the viewport, or null while the desktop is live or
// connecting for the first time (the loader covers that).
export function desktopNotice(input: DesktopStateInput): DesktopNotice | null {
  const { status, phase, error } = input;
  const reason = error ?? undefined;
  if (phase === "reconnecting") {
    return {
      title: "Reconnecting…",
      detail: `Attempt ${input.attempt} of ${RECONNECT_MAX_ATTEMPTS}`,
      tone: "pending",
      action: "none",
      busy: true,
    };
  }
  if (phase === "waiting") {
    if (!input.online)
      return {
        title: "You are offline",
        detail: "The desktop reconnects as soon as the network is back.",
        tone: "pending",
        action: "waiting",
      };
    return {
      title: "Connection lost",
      detail: withDuration(
        input.secondsLeft > 0
          ? `Reconnecting in ${input.secondsLeft}s.`
          : "Reconnecting…",
        input.lastedMs,
      ),
      tone: "pending",
      action: "waiting",
    };
  }
  if (phase === "exhausted")
    return {
      title: "Connection lost",
      detail: withDuration(
        `Could not reconnect after ${RECONNECT_MAX_ATTEMPTS} attempts.${reason ? ` ${reason}` : ""}`,
        input.lastedMs,
      ),
      tone: "down",
      action: "reconnect",
    };
  switch (status) {
    case "ready":
    case "connecting":
      return null;
    case "auth-failed":
      return {
        title: "Authentication failed",
        detail:
          reason ??
          "The remote desktop rejected the credentials. Check the connection settings.",
        tone: "down",
        action: "reconnect",
        actionLabel: "Try again",
      };
    case "credentials-required":
      return {
        title: "Credentials required",
        detail:
          "The remote desktop asks for credentials that this connection does not provide.",
        tone: "down",
        action: "none",
      };
    case "recording-unsupported":
      return {
        title: "Recording unavailable",
        detail:
          "This connection requires recording, but your browser cannot capture the session.",
        tone: "down",
        action: "none",
      };
    case "recording-failed":
      return {
        title: "Recording could not start",
        detail: "This connection requires recording, so it was not opened.",
        tone: "down",
        action: "reconnect",
      };
    case "evicted":
      return {
        title: "Disconnected to save resources",
        detail: withDuration(
          "Too many live sessions were open in the background.",
          input.lastedMs,
        ),
        tone: "info",
        action: "reconnect",
      };
    case "disconnected":
      return {
        title: "Session ended",
        detail: withDuration(
          reason ?? "The remote desktop closed the session.",
          input.lastedMs,
        ),
        tone: "info",
        action: "reconnect",
      };
    case "missing-route":
      return {
        title: "No desktop stream",
        detail: "This panel does not declare a stream to connect to.",
        tone: "down",
        action: "none",
      };
    case "connection-lost":
      return {
        title: "Connection lost",
        detail: withDuration(reason, input.lastedMs),
        tone: "down",
        action: "reconnect",
      };
    default:
      return {
        title: "Could not connect",
        detail: reason,
        tone: "down",
        action: "reconnect",
      };
  }
}

// The notice's button label, or none. A stream the server refused for good
// offers no Reconnect, which could only fail the same way.
export function noticeActionLabel(
  notice: DesktopNotice | null,
  closeCode: number | undefined,
): string | undefined {
  if (!notice || notice.action === "none") return undefined;
  if (notice.action === "waiting") return "Reconnect now";
  if (isFinalCloseCode(closeCode)) return undefined;
  return notice.actionLabel ?? "Reconnect";
}

// The toolbar's short status label.
export function statusLabel(input: DesktopStateInput): {
  label: string;
  tone: Tone;
} {
  if (input.status === "ready") return { label: "Connected", tone: "ok" };
  if (input.phase === "reconnecting")
    return { label: "Reconnecting…", tone: "pending" };
  if (input.phase === "waiting")
    return {
      label: input.online ? `Reconnecting in ${input.secondsLeft}s` : "Offline",
      tone: "pending",
    };
  if (input.status === "connecting")
    return { label: "Connecting…", tone: "pending" };
  if (input.status === "evicted" || input.status === "disconnected")
    return { label: "Disconnected", tone: "info" };
  return { label: "Not connected", tone: "down" };
}
