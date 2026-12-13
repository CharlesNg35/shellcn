import type { Directive, DirectiveBinding, VNode } from "vue";
import Tooltip from "primevue/tooltip";

type Hook = (
  el: HTMLElement,
  binding: DirectiveBinding,
  vnode: VNode,
  prev: VNode | null,
) => void;

interface FocusHandlers {
  show: () => void;
  hide: () => void;
}

const handlers = new WeakMap<HTMLElement, FocusHandlers>();

function keyboardFocused(el: HTMLElement): boolean {
  try {
    return el.matches(":focus-visible");
  } catch {
    return true;
  }
}

// PrimeVue's tooltip listens to either hover or focus, never both. Icon-only
// controls need their label on keyboard focus too, so a keyboard focus replays
// the hover the directive already handles (pointer focus does not, so a click
// does not pop a tooltip).
const base = Tooltip as unknown as Record<string, Hook | undefined>;

export const KeyboardTooltip = {
  ...Tooltip,
  mounted(el, binding, vnode, prev) {
    base.mounted?.(el, binding, vnode, prev);
    const show = () => {
      if (keyboardFocused(el)) el.dispatchEvent(new MouseEvent("mouseenter"));
    };
    const hide = () => el.dispatchEvent(new MouseEvent("mouseleave"));
    el.addEventListener("focus", show);
    el.addEventListener("blur", hide);
    handlers.set(el, { show, hide });
  },
  unmounted(el, binding, vnode, prev) {
    const h = handlers.get(el);
    if (h) {
      el.removeEventListener("focus", h.show);
      el.removeEventListener("blur", h.hide);
      handlers.delete(el);
    }
    base.unmounted?.(el, binding, vnode, prev);
  },
} as Directive<HTMLElement>;
