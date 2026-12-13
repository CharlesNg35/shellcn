import { onScopeDispose, watch, type Ref, type ShallowRef } from "vue";
import { useEventListener } from "@vueuse/core";
import type { IDisposable, Terminal } from "@xterm/xterm";

const ESC = "\x1b";
// The keyCode browsers report for a key an IME is handling.
const IME_KEY = 229;

// The bytes xterm sends for a paste into a terminal in the given mode.
export function pasteBytes(text: string, bracketed: boolean): string {
  const prepared = text.replace(/\r?\n/g, "\r");
  return bracketed ? `\x1b[200~${prepared}\x1b[201~` : prepared;
}

// After an IME event, xterm sends the text it read from its textarea in a timer
// it starts during that event; this outlives that timer by one more turn.
function afterImeSettles(done: () => void): void {
  setTimeout(() => setTimeout(done));
}

// xterm's onData also carries what the terminal answers on its own: device and
// cursor reports, colour queries, focus and mouse reports. Only what the user
// typed, pasted or composed is theirs to mirror elsewhere.
//  - Keys and pastes are announced with their exact text just before xterm
//    sends it, and only data matching an announcement counts.
//  - IME text is read by xterm from its textarea, so it may not match what the
//    composition events said (Korean, a composition ended by another key, or
//    one followed at once by a plain character). Instead, everything sent while
//    a composition is open or settling counts, except the terminal's replies,
//    which always start with ESC and composed text never does.
export function useUserInput(
  host: Ref<HTMLElement | null>,
  term: ShallowRef<Terminal | null>,
) {
  const expected: string[] = [];
  let pasting: string | null = null;
  let composing = false;
  let settling = 0;
  let keySub: IDisposable | null = null;

  function expect(text: string): void {
    if (!text) return;
    expected.push(text);
    afterImeSettles(() => forget(text));
  }

  function forget(text: string): boolean {
    const at = expected.indexOf(text);
    if (at < 0) return false;
    expected.splice(at, 1);
    return true;
  }

  function imeTurn(): void {
    settling += 1;
    afterImeSettles(() => (settling -= 1));
  }

  watch(
    term,
    (t) => {
      keySub?.dispose();
      keySub = t?.onKey(({ key }) => expect(key)) ?? null;
    },
    { immediate: true },
  );
  onScopeDispose(() => keySub?.dispose());

  const capture = { capture: true };
  useEventListener(host, "compositionstart", () => (composing = true), capture);
  useEventListener(
    host,
    "compositionend",
    () => {
      composing = false;
      imeTurn();
    },
    capture,
  );
  useEventListener(
    host,
    "keydown",
    (event: KeyboardEvent) => {
      if (event.keyCode === IME_KEY || event.isComposing) imeTurn();
    },
    capture,
  );
  useEventListener(
    host,
    "input",
    (event: Event) => {
      const input = event as InputEvent;
      if (input.inputType === "insertText" && input.data) expect(input.data);
    },
    capture,
  );

  return {
    // Runs a paste into the terminal, which xterm turns into onData at once.
    paste(text: string): void {
      const t = term.value;
      if (!t) return;
      pasting = text;
      try {
        t.paste(text);
      } finally {
        pasting = null;
      }
    },
    // Types text as if from the keyboard (e.g. the Enter that runs an
    // inserted snippet).
    type(text: string): void {
      const t = term.value;
      if (!t || !text) return;
      expect(text);
      t.input(text, true);
    },
    // The pasted text when data is the paste in progress, so each target can
    // frame it for its own paste mode.
    pastedText(): string | null {
      return pasting;
    },
    isUser(data: string): boolean {
      if (pasting !== null) return true;
      if (forget(data)) return true;
      return (composing || settling > 0) && !data.includes(ESC);
    },
  };
}
