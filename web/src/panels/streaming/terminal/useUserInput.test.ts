import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { defineComponent, h, ref, shallowRef } from "vue";
import { mount } from "@vue/test-utils";
import type { Terminal } from "@xterm/xterm";
import { pasteBytes, useUserInput } from "./useUserInput";

const IME_KEY = 229;

// Replays the order in which browsers fire IME events and xterm sends data,
// recording which data would be mirrored to other panes.
function setup() {
  const host = document.createElement("div");
  const textarea = document.createElement("textarea");
  host.appendChild(textarea);
  document.body.appendChild(host);
  const keyFns: Array<(event: { key: string }) => void> = [];
  const mirrored: string[] = [];
  const framed: Array<string | null> = [];
  let input!: ReturnType<typeof useUserInput>;
  const fake = {
    onKey(fn: (event: { key: string }) => void) {
      keyFns.push(fn);
      return { dispose() {} };
    },
    paste(text: string) {
      send(pasteBytes(text, false));
    },
  };
  const wrapper = mount(
    defineComponent({
      setup() {
        input = useUserInput(
          ref(host),
          shallowRef(fake as unknown as Terminal),
        );
        return () => h("div");
      },
    }),
  );

  function send(data: string): void {
    if (!input.isUser(data)) return;
    mirrored.push(data);
    framed.push(input.pastedText());
  }
  const fire = (event: Event) => textarea.dispatchEvent(event);
  const composition = (type: string, data = "") =>
    fire(new CompositionEvent(type, { data, bubbles: true }));
  const keydown = (keyCode: number, isComposing = false) =>
    fire(new KeyboardEvent("keydown", { keyCode, isComposing, bubbles: true }));
  // xterm announces a plain key, then sends it.
  const key = (data: string) => {
    for (const fn of keyFns) fn({ key: data });
    send(data);
  };
  // xterm reads composed text from its textarea in a timer started by the event.
  const later = (data: string) => setTimeout(() => send(data));
  const cleanup = () => {
    wrapper.unmount();
    host.remove();
  };
  return {
    input,
    mirrored,
    framed,
    send,
    composition,
    keydown,
    key,
    later,
    cleanup,
  };
}

let ctx: ReturnType<typeof setup>;

beforeEach(() => {
  vi.useFakeTimers();
  ctx = setup();
});
afterEach(() => {
  ctx.cleanup();
  vi.useRealTimers();
});

describe("user input", () => {
  it("mirrors typed keys but never the terminal's own replies", async () => {
    ctx.key("l");
    ctx.send("\x1b[?1;2c");
    ctx.key("\r");
    await vi.runAllTimersAsync();
    ctx.send("\x1b[12;1R");
    ctx.send("l");

    expect(ctx.mirrored).toEqual(["l", "\r"]);
  });

  it("mirrors a Korean syllable xterm reads from its textarea, not compositionend", async () => {
    ctx.keydown(IME_KEY);
    ctx.composition("compositionstart");
    ctx.composition("compositionupdate", "ㅎ");
    ctx.keydown(IME_KEY, true);
    ctx.composition("compositionupdate", "하");
    ctx.keydown(IME_KEY, true);
    ctx.composition("compositionupdate", "한");
    // Chromium can report the syllable before the last jamo moved on.
    ctx.composition("compositionend", "하");
    ctx.later("한");
    await vi.runAllTimersAsync();
    ctx.key("\r");

    expect(ctx.mirrored).toEqual(["한", "\r"]);
  });

  it("mirrors a run of Hangul syllables composed back to back", async () => {
    for (const [jamo, syllable] of [
      ["ㄱ", "가"],
      ["ㄴ", "나"],
    ]) {
      ctx.keydown(IME_KEY);
      ctx.composition("compositionstart");
      ctx.composition("compositionupdate", jamo);
      ctx.keydown(IME_KEY, true);
      ctx.composition("compositionupdate", syllable);
      ctx.composition("compositionend", syllable);
      ctx.later(syllable);
    }
    await vi.runAllTimersAsync();

    expect(ctx.mirrored).toEqual(["가", "나"]);
  });

  it("mirrors a composition that a plain key finishes before compositionend", async () => {
    ctx.keydown(IME_KEY);
    ctx.composition("compositionstart");
    ctx.composition("compositionupdate", "한");
    // Enter during a composition: xterm sends the composed text at once from
    // its keydown handler, then the key itself.
    ctx.keydown(13, true);
    ctx.send("한");
    ctx.key("\r");
    ctx.composition("compositionend", "한");
    await vi.runAllTimersAsync();

    expect(ctx.mirrored).toEqual(["한", "\r"]);
  });

  it("mirrors a composition and the plain character typed right after it as one chunk", async () => {
    ctx.keydown(IME_KEY);
    ctx.composition("compositionstart");
    ctx.composition("compositionupdate", "가");
    ctx.composition("compositionend", "가");
    ctx.keydown(IME_KEY);
    ctx.later("가2");
    await vi.runAllTimersAsync();

    expect(ctx.mirrored).toEqual(["가2"]);
  });

  it("mirrors what an active IME types outside a composition", async () => {
    // Punctuation with an IME on: a 229 keydown, no composition, and xterm
    // sends the textarea's change in a timer.
    ctx.keydown(IME_KEY);
    ctx.later("。");
    await vi.runAllTimersAsync();
    ctx.keydown(65, true);
    ctx.later("、");
    await vi.runAllTimersAsync();
    ctx.keydown(65);
    ctx.later("x");
    await vi.runAllTimersAsync();

    expect(ctx.mirrored).toEqual(["。", "、"]);
  });

  it("never mirrors a reply the terminal sends while a composition is open", async () => {
    ctx.keydown(IME_KEY);
    ctx.composition("compositionstart");
    ctx.composition("compositionupdate", "ㅎ");
    ctx.send("\x1b[I");
    ctx.send("\x1b[?1;2c");
    ctx.composition("compositionend", "ㅎ");
    ctx.send("\x1b[O");
    ctx.later("ㅎ");
    await vi.runAllTimersAsync();
    ctx.send("ㅎ");

    expect(ctx.mirrored).toEqual(["ㅎ"]);
  });

  it("mirrors a paste and reports its text so each pane can frame it", () => {
    ctx.input.paste("a\nb");
    ctx.key("x");

    expect(ctx.mirrored).toEqual(["a\rb", "x"]);
    expect(ctx.framed).toEqual(["a\nb", null]);
    expect(pasteBytes("a\nb", true)).toBe("\x1b[200~a\rb\x1b[201~");
  });
});
