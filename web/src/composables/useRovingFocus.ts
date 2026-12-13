import { ref, type Ref } from "vue";

const STEPS: Record<string, number | "first" | "last"> = {
  ArrowRight: 1,
  ArrowDown: 1,
  ArrowLeft: -1,
  ArrowUp: -1,
  Home: "first",
  End: "last",
};

// One tab stop for a row of controls (the WAI-ARIA toolbar pattern): Tab
// enters on the last one used, arrows, Home and End move between them.
export function useRovingFocus(
  container: Ref<HTMLElement | null>,
  selector: string,
) {
  const active = ref(0);

  function items(): HTMLElement[] {
    return [
      ...(container.value?.querySelectorAll<HTMLElement>(selector) ?? []),
    ];
  }

  function indexOf(target: EventTarget | null): number {
    const item = (target as HTMLElement | null)?.closest(selector);
    return item ? items().indexOf(item as HTMLElement) : -1;
  }

  function onKeydown(event: KeyboardEvent): void {
    const step = STEPS[event.key];
    const list = items();
    const from = indexOf(event.target);
    if (step === undefined || from < 0 || !list.length) return;
    const to =
      step === "first"
        ? 0
        : step === "last"
          ? list.length - 1
          : (from + step + list.length) % list.length;
    event.preventDefault();
    active.value = to;
    list[to].focus();
  }

  function onFocusin(event: FocusEvent): void {
    const index = indexOf(event.target);
    if (index >= 0) active.value = index;
  }

  function tabindex(index: number, count: number): 0 | -1 {
    return index === Math.min(active.value, count - 1) ? 0 : -1;
  }

  return { active, onKeydown, onFocusin, tabindex };
}
