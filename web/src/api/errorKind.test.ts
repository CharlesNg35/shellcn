import { describe, expect, it } from "vitest";
import { ApiError } from "./client";
import { errorKind } from "./errorKind";

describe("errorKind", () => {
  it("names a failure from its status", () => {
    expect(errorKind(new ApiError(404, "Session 1 has already ended."))).toBe(
      "Not found",
    );
    expect(errorKind(new ApiError(502, "x"))).toBe("Server error");
    expect(errorKind(new ApiError(418, "x"))).toBe("Failed");
  });
  it("calls a fetch failure a network error", () => {
    expect(errorKind(new TypeError("Failed to fetch"))).toBe("Network");
  });
});
