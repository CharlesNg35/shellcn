import { defineStore } from "pinia";
import { API_BASE, getCsrfToken } from "../api/client";
import {
  closeConnectionSession,
  connectionSessionStatus,
  keepaliveConnectionSession,
  type ConnectionSession,
} from "../api/connectionSession";
import {
  CONNECTION_SESSION_HEARTBEAT_MS,
  MAX_LIVE_CONNECTION_SESSIONS,
} from "./sessionLimits";
import { cleanupConnection } from "./connectionCleanup";
import { ConnectCause } from "../panels/connect/connectError";
import { useConnectionStatusStore } from "./connectionStatus";
import { useCloseGuardsStore } from "./closeGuards";
import { SIGN_IN_ENDED_CODE, useStreamChannelsStore } from "./streamChannels";
import { useWorkspaceStore } from "./workspace";
import { useAuthStore } from "./auth";
import { registerSessionCleanup } from "./session";
import { announceLifecycle } from "./lifecycleNotices";
import { useConnectionsStore } from "./connections";

export const useConnectionSessionsStore = defineStore(
  "connectionSessions",
  () => {
    const inFlight = new Map<string, Promise<boolean>>();
    let heartbeat: ReturnType<typeof setInterval> | undefined;
    let started = false;

    const ws = useWorkspaceStore();
    const live = useConnectionStatusStore();
    const streams = useStreamChannelsStore();
    const auth = useAuthStore();

    function connectedIds(): string[] {
      return ws.connectedIds();
    }

    function applyBackendSession(
      connectionId: string,
      session: ConnectionSession,
    ): boolean {
      live.applySession(connectionId, session);
      switch (session.state) {
        case "connected":
        case "connecting":
          ws.setConnected(connectionId, true);
          if (started) startHeartbeat();
          return true;
        case "error":
          return ws.isConnected(connectionId);
        default:
          ws.setConnected(connectionId, false);
          cleanupConnection(connectionId);
          if (connectedIds().length === 0) stopHeartbeat();
          return false;
      }
    }

    async function keepAlive(
      connectionId: string,
      reportError = false,
    ): Promise<boolean> {
      const existing = inFlight.get(connectionId);
      if (existing) return existing;

      const run = (async () => {
        const wasConnected = ws.isConnected(connectionId);
        live.connecting(connectionId);
        try {
          const session = await keepaliveConnectionSession(connectionId);
          return applyBackendSession(connectionId, session);
        } catch (e) {
          const message = (e as Error).message;
          live.failed(connectionId, message);
          if (!wasConnected) ws.setConnected(connectionId, false);
          if (reportError) throw e;
          return wasConnected;
        } finally {
          inFlight.delete(connectionId);
        }
      })();

      inFlight.set(connectionId, run);
      return run;
    }

    function pulse(): void {
      for (const id of connectedIds()) {
        void keepAlive(id);
      }
    }

    function startHeartbeat(): void {
      if (heartbeat || connectedIds().length === 0) return;
      heartbeat = setInterval(pulse, CONNECTION_SESSION_HEARTBEAT_MS);
    }

    function stopHeartbeat(): void {
      if (!heartbeat) return;
      clearInterval(heartbeat);
      heartbeat = undefined;
    }

    async function connect(
      connectionId: string,
      reportError = false,
    ): Promise<boolean> {
      try {
        const ok = await keepAlive(connectionId, reportError);
        if (ok) await enforceLiveLimit(connectionId);
        return ok;
      } catch {
        return false;
      }
    }

    // Drops a connection's live state on this page only, without asking the
    // server to close anything: for a connection the server says is gone.
    function forget(connectionId: string): void {
      streams.closeWhere((key) => key.startsWith(`${connectionId}:`));
      ws.setConnected(connectionId, false);
      live.clear(connectionId);
      cleanupConnection(connectionId);
      if (connectedIds().length === 0) stopHeartbeat();
    }

    async function closeLiveSession(connectionId: string): Promise<void> {
      forget(connectionId);
      await closeConnectionSession(connectionId);
    }

    function leastRecentlyUsed(keep: string): string | undefined {
      // A session holding guarded work (an open transaction, unsaved edits) is
      // never evicted: closing it would silently lose that work.
      const guards = useCloseGuardsStore();
      const candidates = connectedIds().filter(
        (id) =>
          id !== keep &&
          id !== ws.activeConnectionId &&
          !guards.reasonsForConnection(id).length,
      );
      const rank = (id: string) => {
        const idx = ws.recent.indexOf(id);
        return idx < 0 ? Number.MAX_SAFE_INTEGER : idx;
      };
      return candidates.reduce<string | undefined>(
        (oldest, id) =>
          oldest === undefined || rank(id) > rank(oldest) ? id : oldest,
        undefined,
      );
    }

    async function enforceLiveLimit(
      preferredConnectionId: string,
    ): Promise<void> {
      while (connectedIds().length > MAX_LIVE_CONNECTION_SESSIONS) {
        const victim = leastRecentlyUsed(preferredConnectionId);
        if (!victim) return;
        try {
          await closeLiveSession(victim);
        } catch {
          ws.setConnected(victim, false);
          live.clear(victim);
        }
        const name = useConnectionsStore().byId(victim)?.name ?? victim;
        announceLifecycle({
          summary: `Disconnected “${name}”`,
          detail: `At most ${MAX_LIVE_CONNECTION_SESSIONS} connections stay live at once; the least recently opened one was closed.`,
        });
      }
      if (connectedIds().length === 0) stopHeartbeat();
    }

    async function disconnect(connectionId: string): Promise<void> {
      await closeLiveSession(connectionId);
      if (connectedIds().length === 0) stopHeartbeat();
    }

    function closeAllOnPageHide(): void {
      const headers = new Headers();
      const csrf = getCsrfToken();
      if (csrf) headers.set("X-CSRF-Token", csrf);
      for (const id of connectedIds()) {
        void fetch(
          `${API_BASE}/connections/${encodeURIComponent(id)}/session`,
          {
            method: "DELETE",
            headers,
            keepalive: true,
          },
        ).catch(() => {});
      }
    }

    function confirmBeforePageUnload(event: BeforeUnloadEvent): void {
      if (connectedIds().length === 0) return;
      event.preventDefault();
      event.returnValue = "";
    }

    function start(): void {
      if (started) return;
      started = true;
      window.addEventListener("beforeunload", confirmBeforePageUnload);
      window.addEventListener("pagehide", closeAllOnPageHide);
      startHeartbeat();
    }

    function stop(): void {
      if (!started) return;
      started = false;
      stopHeartbeat();
      window.removeEventListener("beforeunload", confirmBeforePageUnload);
      window.removeEventListener("pagehide", closeAllOnPageHide);
    }

    function reset(): void {
      stop();
      inFlight.clear();
    }

    // A stream ended for lost access may mean the user lost the connection.
    // The server's answer for the connection's session decides what the page
    // shows: a gone connection is forgotten through the API client's gone
    // signal, a closed session shows as disconnected with the stream's reason
    // until the next connect.
    async function recheckAfterAccessLoss(
      key: string,
      code: number,
    ): Promise<void> {
      const connectionId = key.slice(0, key.indexOf(":"));
      if (!connectionId || !ws.isConnected(connectionId)) return;
      const reason = streams.reason(key);
      // The browser session itself ended: every request would now fail, so
      // the stream's reason goes straight to the sign-in page, and the
      // connection waits disconnected for the next connect after it.
      if (code === SIGN_IN_ENDED_CODE) {
        const notice = reason || "Sign in again to reconnect.";
        ws.setConnected(connectionId, false);
        cleanupConnection(connectionId);
        if (connectedIds().length === 0) stopHeartbeat();
        live.failed(connectionId, notice, { cause: ConnectCause.SignedOut });
        auth.endSignIn(notice);
        return;
      }
      try {
        const session = await connectionSessionStatus(connectionId);
        if (
          !applyBackendSession(connectionId, session) &&
          session.state !== "error" &&
          reason
        ) {
          live.failed(connectionId, reason, {
            cause: ConnectCause.AccessEnded,
          });
        }
      } catch {
        // A gone connection is handled by the gone signal; anything else
        // leaves the page as it is until the next heartbeat.
      }
    }
    streams.onAccessLoss((key, code) => void recheckAfterAccessLoss(key, code));

    registerSessionCleanup("connectionSessions", reset);

    return {
      connect,
      disconnect,
      forget,
      connectedIds,
      keepAlive,
      start,
      stop,
      reset,
    };
  },
);
