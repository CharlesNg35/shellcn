import type { ChannelStatus } from "@/stores/streamChannels";
import type { ReconnectPhase } from "./useAutoReconnect";

export type ConnectionTone = "ok" | "pending" | "down";

export interface ConnectionState {
  label: string;
  tone: ConnectionTone;
  // A blocking state shows the overlay with Reconnect over the terminal.
  blocking: boolean;
}

export interface ConnectionInput {
  status: ChannelStatus;
  phase: ReconnectPhase;
  secondsLeft: number;
  online: boolean;
  closeCode?: number;
}

export function connectionState(input: ConnectionInput): ConnectionState {
  const { status, phase } = input;
  if (status === "open")
    return { label: "Connected", tone: "ok", blocking: false };
  if (
    phase === "reconnecting" ||
    (phase === "idle" && status === "connecting")
  ) {
    return {
      label: phase === "reconnecting" ? "Reconnecting…" : "Connecting…",
      tone: "pending",
      blocking: false,
    };
  }
  if (phase === "waiting") {
    if (!input.online) {
      return {
        label: "Offline — waiting for network",
        tone: "pending",
        blocking: true,
      };
    }
    return {
      label:
        input.secondsLeft > 0
          ? `Reconnecting in ${input.secondsLeft}s`
          : "Reconnecting…",
      tone: "pending",
      blocking: true,
    };
  }
  if (phase === "exhausted") {
    return { label: "Connection lost", tone: "down", blocking: true };
  }
  if (status === "closed") {
    return {
      label: input.closeCode === 1000 ? "Session ended" : "Disconnected",
      tone: "down",
      blocking: true,
    };
  }
  return { label: "Connection lost", tone: "down", blocking: true };
}
