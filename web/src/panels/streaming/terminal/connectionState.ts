import { isFinalCloseCode } from "@/composables/streamFailure";
import type { ChannelStatus } from "@/stores/streamChannels";
import type { ReconnectPhase } from "./useAutoReconnect";

export type ConnectionTone = "ok" | "pending" | "down";

export interface ConnectionState {
  label: string;
  // What assistive tech hears: changes only with the phase, never per second.
  announcement: string;
  tone: ConnectionTone;
  // A blocking state shows the overlay with Reconnect over the terminal.
  blocking: boolean;
  // The server refused the stream for good, so there is nothing to reconnect.
  final?: boolean;
}

export interface ConnectionInput {
  status: ChannelStatus;
  phase: ReconnectPhase;
  secondsLeft: number;
  online: boolean;
  closeCode?: number;
  // The stream never opened, so nothing was lost: the open itself failed.
  neverConnected?: boolean;
}

export function connectionState(input: ConnectionInput): ConnectionState {
  const { status, phase } = input;
  if (status === "open") return state("Connected", "ok", false);
  if (
    phase === "reconnecting" ||
    (phase === "idle" && status === "connecting")
  ) {
    return phase === "reconnecting"
      ? state("Reconnecting…", "pending", false, "Reconnecting")
      : state("Connecting…", "pending", false, "Connecting");
  }
  if (phase === "waiting") {
    if (!input.online) {
      return state(
        "Offline — waiting for network",
        "pending",
        true,
        "Offline, waiting for the network to reconnect",
      );
    }
    return state(
      input.secondsLeft > 0
        ? `Reconnecting in ${input.secondsLeft}s`
        : "Reconnecting…",
      "pending",
      true,
      "Connection lost, retrying",
    );
  }
  if (input.neverConnected && input.closeCode !== 1000)
    return state("Couldn't connect", "down", true);
  if (phase === "exhausted") return state("Connection lost", "down", true);
  if (status === "closed") {
    return {
      ...state(
        input.closeCode === 1000 ? "Session ended" : "Disconnected",
        "down",
        true,
      ),
      final: isFinalCloseCode(input.closeCode),
    };
  }
  return state("Connection lost", "down", true);
}

function state(
  label: string,
  tone: ConnectionTone,
  blocking: boolean,
  announcement = label,
): ConnectionState {
  return { label, announcement, tone, blocking };
}
