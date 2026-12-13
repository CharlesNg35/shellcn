import { ConnectCause, connectErrorView } from "@/panels/connect/connectError";
import { ConnLiveState, type ConnLive } from "@/stores/connectionStatus";
import { ConnectionStatus, type ConnectionSummary } from "@/types/projection";

export interface Attention {
  reason: string;
  // Lower is more urgent.
  severity: number;
}

const AGENT_OFFLINE = "agent_offline";

// Security first, then what the user must fix, then what may pass on its own.
const SEVERITY: Record<string, number> = {
  [ConnectCause.IdentityChanged]: 0,
  [ConnectCause.Auth]: 1,
  [AGENT_OFFLINE]: 2,
  [ConnectCause.TLS]: 3,
  [ConnectCause.Untrusted]: 4,
  [ConnectCause.Protocol]: 5,
  [ConnectCause.DNS]: 5,
  [ConnectCause.Refused]: 6,
  [ConnectCause.Unreachable]: 6,
  [ConnectCause.Timeout]: 6,
};
const UNKNOWN_SEVERITY = 7;

function reasonOf(cause = ""): Attention {
  const title =
    cause === AGENT_OFFLINE
      ? "Agent offline"
      : connectErrorView("", cause).title;
  return {
    reason: title === "Could not connect" ? "Last connection failed" : title,
    severity: SEVERITY[cause] ?? UNKNOWN_SEVERITY,
  };
}

// Why a connection needs attention: this tab's live state wins, then the
// server's record of the user's last session. Null when it is fine.
export function attentionOf(
  c: ConnectionSummary,
  live: ConnLive | undefined,
): Attention | null {
  if (c.status === ConnectionStatus.Offline) return reasonOf(AGENT_OFFLINE);
  if (live?.state === ConnLiveState.Error) {
    return reasonOf(
      live.trust?.mismatch ? ConnectCause.IdentityChanged : live.cause,
    );
  }
  if (live?.state === ConnLiveState.Connected) return null;
  if (c.health === "error") return reasonOf(c.healthCause);
  return null;
}
