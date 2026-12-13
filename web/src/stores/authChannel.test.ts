import { describe, expect, it, vi } from "vitest";
import { createAuthChannel } from "./authChannel";

describe("createAuthChannel", () => {
  it("tells sibling tabs signed in as someone else, and only them", async () => {
    const admin = vi.fn();
    const sameUser = vi.fn();
    createAuthChannel(() => "admin", admin);
    createAuthChannel(() => "operator", sameUser);
    const signingIn = createAuthChannel(() => "operator", vi.fn());

    signingIn.announce("operator");
    await vi.waitFor(() => expect(admin).toHaveBeenCalledTimes(1));
    expect(sameUser).not.toHaveBeenCalled();

    signingIn.announce("");
    await vi.waitFor(() => expect(sameUser).toHaveBeenCalledTimes(1));
  });
});
