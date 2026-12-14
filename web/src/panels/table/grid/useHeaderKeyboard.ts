import { nextTick, type Ref } from "vue";
import { useRovingFocus } from "@/composables/useRovingFocus";

export const HEAD_CELL = "th[data-head-cell]";

export const HEAD_CONTROL =
  'button,a,input,select,textarea,[role="button"],[role="separator"],[role="checkbox"]';

export interface HeaderKeyboardOptions {
  // Enter or Space on the header cell itself, such as a sort; returns whether
  // it acted. Enter falls back to entering the cell's controls.
  activate?: (th: HTMLElement, e: KeyboardEvent) => boolean;
  // Down from a header cell, to move into the body below it.
  enterBody?: (th: HTMLElement) => void;
}

function usable(el: HTMLElement): boolean {
  if (el.matches(":disabled")) return false;
  return typeof el.checkVisibility === "function" ? el.checkVisibility() : true;
}

function controls(th: HTMLElement): HTMLElement[] {
  return [...th.querySelectorAll<HTMLElement>(HEAD_CONTROL)].filter(usable);
}

// A grid's header row as one tab stop (the WAI-ARIA grid pattern): arrows,
// Home and End move between header cells, Down enters the body, and F2 or
// Enter hands the keyboard to the controls inside a cell until Escape. The
// controls themselves stay out of the Tab order (tabindex -1), so Tab goes on
// from the header to the rows.
export function useHeaderKeyboard(
  row: Ref<HTMLElement | null>,
  opts: HeaderKeyboardOptions = {},
) {
  const roving = useRovingFocus(row, HEAD_CELL);

  function enterCell(th: HTMLElement): boolean {
    const first = controls(th)[0];
    first?.focus();
    return Boolean(first);
  }

  // A menu opened from the cell returns focus to its button when it closes;
  // that button is out of the Tab order, so focus goes back to the cell.
  let menuFrom: HTMLElement | null = null;

  function openMenu(th: HTMLElement): boolean {
    const menu = th.querySelector<HTMLElement>('[aria-haspopup="menu"]');
    if (!menu) return false;
    menuFrom = th;
    menu.click();
    return true;
  }

  function onFocusin(e: FocusEvent): void {
    const from = menuFrom;
    menuFrom = null;
    const target = e.target as HTMLElement | null;
    if (from && target !== from && target && from.contains(target)) {
      from.focus();
      return;
    }
    roving.onFocusin(e);
  }

  function onCellKey(e: KeyboardEvent, th: HTMLElement): boolean {
    switch (e.key) {
      case "ArrowLeft":
      case "ArrowRight":
      case "Home":
      case "End":
        roving.onKeydown(e);
        return false;
      case "ArrowDown":
        if (e.altKey) return openMenu(th);
        if (!opts.enterBody) return false;
        opts.enterBody(th);
        return true;
      case "Enter":
        return opts.activate?.(th, e) || enterCell(th);
      case " ":
        return opts.activate?.(th, e) ?? false;
      case "F2":
        return enterCell(th);
      case "ContextMenu":
        return openMenu(th);
      case "F10":
        return e.shiftKey && openMenu(th);
    }
    return false;
  }

  function onControlKey(e: KeyboardEvent, th: HTMLElement): boolean {
    if (e.key === "Escape") {
      th.focus();
      return true;
    }
    if (e.key !== "ArrowLeft" && e.key !== "ArrowRight") return false;
    const list = controls(th);
    const at = list.indexOf(e.target as HTMLElement);
    if (at < 0) return false;
    const step = e.key === "ArrowRight" ? 1 : -1;
    list[(at + step + list.length) % list.length]!.focus();
    return true;
  }

  function onKeydown(e: KeyboardEvent): void {
    const th = (e.target as HTMLElement | null)?.closest<HTMLElement>(
      HEAD_CELL,
    );
    if (!th || !row.value?.contains(th)) return;
    const handled = e.target === th ? onCellKey(e, th) : onControlKey(e, th);
    if (handled) e.preventDefault();
  }

  function focusCell(selector: string): void {
    void nextTick(() =>
      row.value?.querySelector<HTMLElement>(`${HEAD_CELL}${selector}`)?.focus(),
    );
  }

  return { onKeydown, onFocusin, focusCell };
}
