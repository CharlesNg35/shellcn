import { describe, it, expect, vi } from "vitest";

const require = vi.fn();
vi.mock("primevue/useconfirm", () => ({ useConfirm: () => ({ require }) }));

import { useConfirmAction } from "./useConfirmAction";

describe("useConfirmAction", () => {
  it("asks for a destructive action with a red accept and the warning icon", () => {
    useConfirmAction().confirmDanger({
      header: "Delete",
      message: "Delete it?",
      accept: vi.fn(),
    });
    const opts = require.mock.lastCall![0];
    expect(opts.acceptProps).toMatchObject({
      label: "Delete",
      severity: "danger",
    });
    expect(opts.icon).toBeUndefined();
  });

  it("asks for a non-destructive action with a primary accept and the info icon", () => {
    const accept = vi.fn();
    useConfirmAction().confirmAction({
      header: "Unlock sign-in",
      message: "Unlock?",
      acceptLabel: "Unlock",
      accept,
    });
    const opts = require.mock.lastCall![0];
    expect(opts.acceptProps).toEqual({ label: "Unlock", severity: undefined });
    expect(opts.icon).toBe("info");
    expect(opts.defaultFocus).toBe("reject");
    opts.accept();
    expect(accept).toHaveBeenCalledOnce();
  });
});
