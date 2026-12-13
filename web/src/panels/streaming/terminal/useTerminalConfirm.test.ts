import { describe, expect, it, vi } from "vitest";
import { nextTick, ref } from "vue";
import { useTerminalConfirm } from "./useTerminalConfirm";

const frame = (value: object) =>
  btoa(String.fromCharCode(...new TextEncoder().encode(JSON.stringify(value))));

describe("useTerminalConfirm", () => {
  it("opens the dialog from a frame and answers with a control frame", () => {
    const send = vi.fn(() => true);
    const c = useTerminalConfirm(ref(true), send);
    c.handle(
      frame({
        id: "a1",
        title: "Run FLUSHDB?",
        message: "FLUSHDB is a dangerous command. Délète all keys.",
        command: "FLUSHDB",
        button: "Run FLUSHDB",
        phrase: "FLUSHDB",
        danger: true,
      }),
    );
    expect(c.view.value).toMatchObject({
      header: "Run FLUSHDB?",
      button: "Run FLUSHDB",
      message: "FLUSHDB is a dangerous command. Délète all keys.",
      phrase: "FLUSHDB",
      targets: ["FLUSHDB"],
      critical: true,
      tone: "danger",
    });
    expect(c.action.value?.label).toBe("Run FLUSHDB?");

    c.answer(true);
    expect(send).toHaveBeenCalledWith({
      type: "confirm",
      id: "a1",
      ok: true,
      phrase: "FLUSHDB",
    });
    expect(c.action.value).toBeNull();
  });

  it("a settle frame closes the prompt, so a replayed buffer stays closed", () => {
    const send = vi.fn(() => true);
    const c = useTerminalConfirm(ref(true), send);
    c.handle(frame({ id: "a1", title: "Run SET?" }));
    c.handle(frame({ id: "a1", settled: true }));
    expect(c.action.value).toBeNull();
    c.answer(true);
    expect(send).not.toHaveBeenCalled();
  });

  it("ignores malformed frames and a settle for another prompt", () => {
    const c = useTerminalConfirm(
      ref(true),
      vi.fn(() => true),
    );
    expect(c.handle("not base64 json")).toBe(true);
    c.handle(frame({ id: "big", title: "x".repeat(20000) }));
    expect(c.action.value).toBeNull();
    c.handle(frame({ id: "a1", title: "Run SET?" }));
    c.handle(frame({ id: "other", settled: true }));
    expect(c.view.value?.tone).toBe("warn");
    expect(c.view.value?.phrase).toBe("");
  });

  it("drops the prompt when the stream closes", async () => {
    const open = ref(true);
    const c = useTerminalConfirm(
      open,
      vi.fn(() => true),
    );
    c.handle(frame({ id: "a1", title: "Run SET?" }));
    open.value = false;
    await nextTick();
    expect(c.action.value).toBeNull();
  });
});
