export const ConnectCause = {
  Refused: "refused",
  Timeout: "timeout",
  DNS: "dns",
  Auth: "auth",
  TLS: "tls",
  Unreachable: "unreachable",
  Protocol: "protocol",
  Untrusted: "untrusted",
  IdentityChanged: "identity_changed",
  // Set by the client when a stream closed because access or the sign-in ended.
  AccessEnded: "access_ended",
  SignedOut: "signed_out",
} as const;
export type ConnectCause = (typeof ConnectCause)[keyof typeof ConnectCause];

export interface ConnectErrorView {
  title: string;
  hint: string;
  detail: string;
}

const views: Record<ConnectCause, Omit<ConnectErrorView, "detail">> = {
  refused: {
    title: "Connection refused",
    hint: "The host answered but nothing is listening on that port. Check the port and that the service is running.",
  },
  timeout: {
    title: "Timed out",
    hint: "The host did not answer in time. Check the address, firewalls and VPN, or whether the server is overloaded.",
  },
  dns: {
    title: "Host not found",
    hint: "The host name could not be resolved. Check it for typos, or use an IP address.",
  },
  auth: {
    title: "Authentication failed",
    hint: "The server rejected the credentials. Check the username, password, key or token.",
  },
  tls: {
    title: "TLS / certificate problem",
    hint: "The secure handshake failed. Check the TLS settings and that the certificate is trusted for this host.",
  },
  unreachable: {
    title: "Network unreachable",
    hint: "No route to the host. Check the network, VPN or the agent this connection goes through.",
  },
  protocol: {
    title: "Unexpected response",
    hint: "Something answered on that port, but not the expected service. Check the port and protocol.",
  },
  untrusted: {
    title: "Server identity not verified",
    hint: "The server is reachable but its identity is not trusted yet. Connect to review the fingerprint and trust it.",
  },
  identity_changed: {
    title: "Server identity changed",
    hint: "The server presented a different identity from the one pinned. This may be an attack; connect to compare the fingerprints before trusting it.",
  },
  access_ended: {
    title: "Access ended",
    hint: "Your access to this connection, or to the credential it signs in with, was removed. Ask its owner to restore it.",
  },
  signed_out: {
    title: "Signed out",
    hint: "Your sign-in ended: it expired, was signed out, or a password change replaced it. Sign in again to reconnect.",
  },
};

export function connectErrorView(
  message: string,
  cause?: string,
): ConnectErrorView {
  const detail = message.trim();
  const known = cause && cause in views ? views[cause as ConnectCause] : null;
  return known
    ? { ...known, detail }
    : {
        title: "Could not connect",
        hint: "Check the connection settings and try again.",
        detail,
      };
}
