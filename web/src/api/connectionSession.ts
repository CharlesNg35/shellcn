import { api } from "./client";

export const ConnectionSessionState = {
  Idle: "idle",
  Connecting: "connecting",
  Connected: "connected",
  Closed: "closed",
  Error: "error",
} as const;
export type ConnectionSessionState =
  (typeof ConnectionSessionState)[keyof typeof ConnectionSessionState];

// A server identity the user must verify before the connection may proceed.
export interface TrustChallenge {
  field: string;
  value: string;
  kind: string;
  subject?: string;
  issuer?: string;
  notAfter?: string;
  mismatch?: boolean;
  expected?: string;
  description?: string;
}

export interface ConnectionSession {
  state: ConnectionSessionState;
  reason?: string;
  trust?: TrustChallenge;
  cause?: string;
  channels: number;
  streams: number;
  lastSeen?: string;
  lastHealthCheck?: string;
  idleExpiresIn?: number;
  // Routes the session refuses outright (a read-only connection's writes).
  blockedRoutes?: Record<string, string>;
}

export function connectionSessionStatus(
  connectionId: string,
): Promise<ConnectionSession> {
  return api.get<ConnectionSession>(
    `/connections/${encodeURIComponent(connectionId)}/session`,
  );
}

export function keepaliveConnectionSession(
  connectionId: string,
): Promise<ConnectionSession> {
  return api.post<ConnectionSession>(
    `/connections/${encodeURIComponent(connectionId)}/session`,
  );
}

export function trustConnectionIdentity(
  connectionId: string,
  value: string,
): Promise<unknown> {
  return api.post(
    `/connections/${encodeURIComponent(connectionId)}/session/trust`,
    { value },
  );
}

export function closeConnectionSession(connectionId: string): Promise<unknown> {
  return api.del(`/connections/${encodeURIComponent(connectionId)}/session`);
}
