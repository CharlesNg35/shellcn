import { onScopeDispose, watch, type Ref, type ShallowRef } from "vue";
import { useEventListener } from "@vueuse/core";
import type { IDisposable, Terminal } from "@xterm/xterm";

// xterm's onData also carries what the terminal answers on its own: device and
// cursor reports, colour queries, focus and mouse reports. Only what the user
// typed, pasted or composed is theirs to mirror elsewhere, so each user input
// is announced with its exact text just before xterm sends it, and only data
// matching one of those announcements counts.
export function useUserInput(
  host: Ref<HTMLElement | null>,
  term: ShallowRef<Terminal | null>,
) {
  const expected: string[] = [];
  let pasting = false;
  let keySub: IDisposable | null = null;

  function expect(text: string): void {
    if (!text) return;
    expected.push(text);
    // IME text reaches onData in a timer xterm starts after this event, so the
    // announcement outlives it by one more turn, and no longer.
    setTimeout(() => setTimeout(() => forget(text)));
  }

  function forget(text: string): void {
    const at = expected.indexOf(text);
    if (at >= 0) expected.splice(at, 1);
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

  useEventListener(
    host,
    "compositionend",
    (event: CompositionEvent) => expect(event.data),
    { capture: true },
  );
  useEventListener(
    host,
    "input",
    (event: Event) => {
      const input = event as InputEvent;
      if (input.inputType === "insertText" && input.data) expect(input.data);
    },
    { capture: true },
  );

  return {
    // Runs a paste into the terminal, which xterm turns into onData at once.
    paste(text: string): void {
      const t = term.value;
      if (!t) return;
      pasting = true;
      try {
        t.paste(text);
      } finally {
        pasting = false;
      }
    },
    isUser(data: string): boolean {
      if (pasting) return true;
      const at = expected.indexOf(data);
      if (at < 0) return false;
      expected.splice(at, 1);
      return true;
    },
  };
}
