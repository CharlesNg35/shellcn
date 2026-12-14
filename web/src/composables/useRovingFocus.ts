import { onMounted, type Ref } from "vue";
import { useMutationObserver, useResizeObserver } from "@vueuse/core";

type Step = number | "first" | "last";
export type RovingOrientation = "horizontal" | "vertical" | "both";

const EDGES: Record<string, Step> = { Home: "first", End: "last" };
const ACROSS: Record<string, Step> = { ArrowRight: 1, ArrowLeft: -1 };
const DOWN: Record<string, Step> = { ArrowDown: 1, ArrowUp: -1 };

// A horizontal toolbar leaves Up and Down to the focused control, so a menu
// button still opens its menu with ArrowDown.
function stepsFor(orientation: RovingOrientation): Record<string, Step> {
  if (orientation === "horizontal") return { ...ACROSS, ...EDGES };
  if (orientation === "vertical") return { ...DOWN, ...EDGES };
  return { ...ACROSS, ...DOWN, ...EDGES };
}

function usable(el: HTMLElement): boolean {
  if (el.matches(":disabled")) return false;
  return typeof el.checkVisibility === "function" ? el.checkVisibility() : true;
}

// One tab stop for a row of controls (the WAI-ARIA toolbar pattern): Tab
// enters on the last one used, arrows, Home and End move between them. The
// stop is kept on the DOM and skips hidden or disabled controls, so controls
// that come and go (v-if, container queries) stay covered.
export function useRovingFocus(
  container: Ref<HTMLElement | null>,
  selector: string,
  { orientation = "both" }: { orientation?: RovingOrientation } = {},
) {
  const steps = stepsFor(orientation);
  let current: HTMLElement | null = null;
  // Until the user picks a control, the stop stays on the first one, even
  // when controls render in late ahead of it.
  let chosen = false;

  function all(): HTMLElement[] {
    return [
      ...(container.value?.querySelectorAll<HTMLElement>(selector) ?? []),
    ];
  }

  function apply(): void {
    const candidates = all();
    const items = candidates.filter(usable);
    if (!chosen || !current || !items.includes(current))
      current = items[0] ?? null;
    for (const el of candidates) {
      const tabIndex = el === current ? "0" : "-1";
      if (el.getAttribute("tabindex") !== tabIndex) {
        el.setAttribute("tabindex", tabIndex);
      }
    }
  }

  function itemOf(target: EventTarget | null): HTMLElement | null {
    const item = (target as HTMLElement | null)?.closest<HTMLElement>(selector);
    return item && container.value?.contains(item) ? item : null;
  }

  function onKeydown(event: KeyboardEvent): void {
    const step = steps[event.key];
    const items = all().filter(usable);
    const from = items.indexOf(itemOf(event.target) as HTMLElement);
    if (step === undefined || from < 0) return;
    const to =
      step === "first"
        ? 0
        : step === "last"
          ? items.length - 1
          : (from + step + items.length) % items.length;
    event.preventDefault();
    chosen = true;
    current = items[to];
    apply();
    current.focus();
  }

  function onFocusin(event: FocusEvent): void {
    const item = itemOf(event.target);
    if (!item) return;
    chosen = true;
    current = item;
    apply();
  }

  onMounted(apply);
  useMutationObserver(container, apply, {
    childList: true,
    subtree: true,
    attributeFilter: ["disabled"],
  });
  useResizeObserver(container, apply);

  return { apply, onKeydown, onFocusin };
}
