import { ApiError } from "./client";

const KINDS: Record<number, string> = {
  400: "Invalid",
  401: "Signed out",
  403: "Forbidden",
  404: "Not found",
  409: "Conflict",
  413: "Too large",
  429: "Rate limited",
  501: "Not supported",
  503: "Unavailable",
  504: "Timed out",
};

// errorKind names the class of a failed call from its HTTP status, so the
// server's message can stay a plain sentence.
export function errorKind(e: unknown): string {
  if (e instanceof ApiError) {
    return KINDS[e.status] ?? (e.status >= 500 ? "Server error" : "Failed");
  }
  return e instanceof TypeError ? "Network" : "Failed";
}
