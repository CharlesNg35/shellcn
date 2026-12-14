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
import { useConnectionStatusStore } from "./connectionStatus";
import { useCloseGuardsStore } from "./closeGuards";
import { useStreamChannelsStore } from "./streamChannels";
import { useWorkspaceStore } from "./workspace";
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

    // Deleting a connection ends its streams for lost access while the delete
    // is still in flight; asking the server about a connection that is being
    // deleted only earns a 404, so those streams are not rechecked.
    const deleting = new Set<string>();

    async function deleteConnection(
      connectionId: string,
      remove: () => Promise<unknown>,
    ): Promise<void> {
      deleting.add(connectionId);
      try {
        await remove();
        forget(connectionId);
      } finally {
        deleting.delete(connectionId);
      }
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
    // signal, a closed session shows as disconnected.
    async function recheckAfterAccessLoss(key: string): Promise<void> {
      const connectionId = key.slice(0, key.indexOf(":"));
      if (!connectionId || !ws.isConnected(connectionId)) return;
      if (deleting.has(connectionId)) return;
      try {
        applyBackendSession(
          connectionId,
          await connectionSessionStatus(connectionId),
        );
      } catch {
        // A gone connection is handled by the gone signal; anything else
        // leaves the page as it is until the next heartbeat.
      }
    }
    streams.onAccessLoss((key) => void recheckAfterAccessLoss(key));

    registerSessionCleanup("connectionSessions", reset);

    return {
      connect,
      disconnect,
      deleteConnection,
      forget,
      connectedIds,
      keepAlive,
      start,
      stop,
      reset,
    };
  },
);
