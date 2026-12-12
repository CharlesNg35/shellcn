import type { Ref } from "vue";
import type { FileEntry } from "@/types/projection";

const PAGE = 10;
const TYPE_AHEAD_RESET_MS = 700;

export type ListKeyAction =
  | { kind: "focus"; index: number }
  | { kind: "open"; index: number }
  | { kind: "toggle"; index: number }
  | { kind: "range"; index: number; paths: string[] }
  | { kind: "rename"; index: number }
  | { kind: "delete"; index: number }
  | { kind: "all" }
  | { kind: "up" };

// Finder-style keys for a file list: the caller owns focus and selection and
// applies the action this returns.
export function useListKeyboard(entries: Ref<FileEntry[]>) {
  let anchor: number | null = null;
  let typed = "";
  let typedAt = 0;

  function clamp(i: number): number {
    return Math.max(0, Math.min(entries.value.length - 1, i));
  }

  function rangeTo(index: number): string[] {
    const from = anchor ?? index;
    const [lo, hi] = from <= index ? [from, index] : [index, from];
    return entries.value.slice(lo, hi + 1).map((e) => e.path);
  }

  function typeAhead(char: string, current: number): number {
    const now = Date.now();
    typed = now - typedAt > TYPE_AHEAD_RESET_MS ? char : typed + char;
    typedAt = now;
    const prefix = typed.toLowerCase();
    const list = entries.value;
    const start = typed.length > 1 ? current : current + 1;
    for (let n = 0; n < list.length; n++) {
      const i = (start + n) % list.length;
      if (list[i].name.toLowerCase().startsWith(prefix)) return i;
    }
    return current;
  }

  // While a name is being typed, Space continues it if some name goes on with
  // a space; otherwise it toggles the row as usual.
  function typing(): boolean {
    if (typed === "" || Date.now() - typedAt > TYPE_AHEAD_RESET_MS)
      return false;
    const prefix = `${typed} `.toLowerCase();
    return entries.value.some((e) => e.name.toLowerCase().startsWith(prefix));
  }

  function move(event: KeyboardEvent, index: number): ListKeyAction {
    if (event.shiftKey) {
      anchor ??= Math.min(Math.max(index, 0), entries.value.length - 1);
      return { kind: "range", index, paths: rangeTo(index) };
    }
    anchor = null;
    return { kind: "focus", index };
  }

  function handle(event: KeyboardEvent, current: number): ListKeyAction | null {
    if (!entries.value.length) return null;
    const mod = event.ctrlKey || event.metaKey;
    if (mod && event.key.toLowerCase() === "a") return { kind: "all" };
    if (mod || event.altKey) return null;
    switch (event.key) {
      case "ArrowDown":
        return move(event, clamp(current + 1));
      case "ArrowUp":
        return move(event, clamp(current - 1));
      case "Home":
        return move(event, 0);
      case "End":
        return move(event, entries.value.length - 1);
      case "PageDown":
        return move(event, clamp(current + PAGE));
      case "PageUp":
        return move(event, clamp(current - PAGE));
      case "Enter":
        return { kind: "open", index: current };
      case "Backspace":
        return { kind: "up" };
      case "F2":
        return { kind: "rename", index: current };
      case "Delete":
        return { kind: "delete", index: current };
      case " ":
        if (typing()) break;
        anchor = current;
        return { kind: "toggle", index: current };
    }
    if (event.key.length === 1) {
      anchor = null;
      return { kind: "focus", index: typeAhead(event.key, current) };
    }
    return null;
  }

  return { handle, rangeTo };
}
