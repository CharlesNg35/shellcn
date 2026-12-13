import { describe, expect, it } from "vitest";
import { cleanMessage, connectErrorView } from "./connectError";

describe("connectError", () => {
  it("strips gRPC-style prefixes from the detail", () => {
    expect(cleanMessage("unavailable: internal: dial tcp: refused")).toBe(
      "dial tcp: refused",
    );
  });

  it("explains a known cause in plain words and keeps the raw detail", () => {
    const view = connectErrorView(
      'unavailable: PostgreSQL ping "x": dial tcp 127.0.0.1:1: connect: connection refused',
      "refused",
    );
    expect(view.title).toBe("Connection refused");
    expect(view.hint).toMatch(/port/);
    expect(view.detail.startsWith("PostgreSQL ping")).toBe(true);
  });

  it("falls back to a generic title for an unknown cause", () => {
    expect(connectErrorView("boom").title).toBe("Could not connect");
    expect(connectErrorView("boom", "weird").title).toBe("Could not connect");
  });
});
