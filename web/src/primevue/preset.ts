import type { ButtonPassThroughMethodOptions } from "primevue/button";
import { cn } from "../utils/cn";
import { BOTTOM_DOCK_ATTR } from "../composables/useDockedBand";
import { onTreeKeydownCapture } from "./treeKeyboard";
import { onTabPanelFocus } from "./tabPanelFocus";
import {
  focusIntoPopover,
  rememberDrawerOpener,
  returnDrawerFocus,
} from "./overlayFocus";

const invalidSurface =
  "aria-invalid:border-rose-500 aria-invalid:hover:border-rose-600 aria-invalid:focus:ring-rose-500/30 has-[[aria-invalid=true]]:border-rose-500 dark:aria-invalid:border-rose-500 dark:has-[[aria-invalid=true]]:border-rose-500";

export const fieldSurface = cn(
  "rounded-md border border-surface-300 bg-surface-0 hover:border-surface-400 dark:border-surface-700 dark:bg-surface-950 dark:hover:border-surface-500",
  invalidSurface,
);

// Form typography shared by every schema-driven and hand-built form.
export const fieldLabel =
  "text-sm font-medium wrap-break-word text-surface-700 dark:text-surface-200";
export const fieldHelp =
  "text-xs leading-relaxed wrap-break-word text-muted-color";
export const fieldError =
  "flex items-start gap-1 text-xs wrap-break-word text-rose-600 dark:text-rose-400";
const focusRing =
  "focus:border-primary-500 focus:ring-2 focus:ring-primary-500/30";
const focusWithinRing =
  "focus-within:border-primary-500 focus-within:ring-2 focus-within:ring-primary-500/30";

// Field padding/typography per PrimeVue `size` ("small"/"large", default normal),
// shared by inputs and selects so every control shrinks consistently.
const fieldSize = {
  small: "px-2 py-1.5 text-xs",
  normal: "px-2.5 py-1.5 text-sm",
  large: "px-3 py-2.5 text-base",
} as const;
const fieldText = {
  small: "text-xs",
  normal: "text-sm",
  large: "text-base",
} as const;

type SizedOptions = { props?: { size?: string } };
function sizeKey(options: SizedOptions): keyof typeof fieldSize {
  const size = options.props?.size;
  return size === "small" || size === "large" ? size : "normal";
}

// Dark placeholders sit a step below muted text so an empty field never
// reads as filled; placeholders are hints, exempt from the 4.5:1 rule.
const inputBaseNoPad = cn(
  "w-full text-surface-800 outline-none transition duration-150 placeholder:text-surface-400 dark:placeholder:text-surface-500 disabled:cursor-not-allowed disabled:bg-surface-100 disabled:text-surface-400 dark:text-surface-100 dark:disabled:bg-surface-800 dark:disabled:text-surface-500",
  fieldSurface,
  focusRing,
);
const inputBase = cn(inputBaseNoPad, fieldSize.normal);

export const inputClass = inputBase;

export const searchInputClass = cn(
  "h-9 w-full py-1.5 pl-9 pr-3 text-sm leading-5 text-surface-800 outline-none transition duration-150 placeholder:text-surface-400 dark:placeholder:text-surface-500 dark:text-surface-100",
  fieldSurface,
  focusRing,
);
export const searchFieldClass = "relative block w-full";
export const searchIconLeftClass =
  "pointer-events-none absolute inset-y-0 left-3 flex items-center justify-center text-muted-color";
export const searchIconRightClass =
  "pointer-events-none absolute inset-y-0 right-3 flex items-center justify-center text-muted-color";

export const dialogRoot = (maxWidth = "max-w-md"): string =>
  cn(
    "flex max-h-[calc(100dvh-2rem)] w-full flex-col overflow-hidden rounded-xl border border-surface-200 bg-surface-0 shadow-2xl ring-1 ring-surface-950/5 dark:border-surface-800 dark:bg-surface-900 dark:ring-surface-0/5",
    maxWidth,
  );

export const drawerRoot = (maxWidth = "max-w-md"): string =>
  cn(
    "fixed right-0 top-0 z-50 flex h-dvh w-full flex-col overflow-hidden border-l border-surface-200 bg-surface-0 text-surface-900 shadow-2xl ring-1 ring-surface-950/5 dark:border-surface-800 dark:bg-surface-950 dark:text-surface-0 dark:ring-surface-0/5",
    maxWidth,
  );

export const btnPrimary =
  "inline-flex min-w-0 items-center justify-center gap-1.5 rounded-md bg-primary-600 px-3 py-1.5 text-sm font-medium text-white shadow-sm transition-colors hover:bg-primary-700 active:bg-primary-800 disabled:opacity-50";
export const btnGhost =
  "inline-flex min-w-0 items-center justify-center gap-1.5 rounded-md px-3 py-1.5 text-sm font-medium text-surface-600 transition-colors hover:bg-surface-100 active:bg-surface-200 disabled:opacity-50 dark:text-surface-300 dark:hover:bg-surface-800 dark:active:bg-surface-700";
export const btnDanger =
  "inline-flex min-w-0 items-center justify-center gap-1.5 rounded-md bg-rose-600 px-3 py-1.5 text-sm font-medium text-white shadow-sm transition-colors hover:bg-rose-700 active:bg-rose-800 disabled:opacity-50";
export const btnPrimaryBlock =
  "flex w-full items-center justify-center gap-1.5 rounded-md bg-primary-600 px-4 py-2.5 text-sm font-medium text-white shadow-sm transition-colors hover:bg-primary-700 active:bg-primary-800 focus-visible:ring-2 focus-visible:ring-primary-500/40 disabled:opacity-50";

// Detail/usage rows live in resizable panes, so they stack on the pane width
// (`@container` on the surrounding <dl>) rather than on viewport breakpoints.
export const opsDetailRow =
  "grid min-h-9 min-w-0 grid-cols-[minmax(0,1fr)_auto] items-start gap-x-3 gap-y-0.5 px-4 py-1.5 text-sm @md:grid-cols-[minmax(7rem,10rem)_minmax(0,1fr)_auto]";
export const opsUsageRow =
  "grid min-w-0 grid-cols-1 gap-2 px-4 py-2 text-sm @md:grid-cols-[minmax(7rem,10rem)_minmax(0,1fr)] @md:gap-3";
export const opsDetailLabel = "text-muted-color";
export const opsDetailValue =
  "min-w-[8ch] wrap-break-word whitespace-pre-wrap text-surface-900 dark:text-surface-100";
export const opsUsageCaption =
  "mt-1 flex min-w-0 flex-wrap items-center justify-between gap-x-3 gap-y-1 text-xs text-muted-color";
export const opsStatGrid =
  "grid grid-cols-[repeat(auto-fit,minmax(10rem,1fr))] gap-3";
// Values kept on screen after their source went away: still readable, clearly
// not live.
export const opsStaleValue = "opacity-60 saturate-50";
export const opsStatTile =
  "rounded-lg border border-surface-200 bg-surface-50 px-3 py-2 dark:border-surface-800 dark:bg-surface-900/60";

const buttonBase =
  "inline-flex min-w-0 items-center justify-center gap-1.5 whitespace-nowrap rounded-md text-sm font-medium outline-none transition-colors focus-visible:ring-2 focus-visible:ring-primary-500/40 disabled:pointer-events-none disabled:opacity-50";

const segmentOption =
  "inline-flex h-6 w-6 cursor-pointer items-center justify-center rounded text-muted-color transition-colors hover:bg-surface-100 hover:text-surface-800 data-[p-checked=true]:bg-surface-100 data-[p-checked=true]:text-surface-900 dark:hover:bg-surface-800 dark:hover:text-surface-100 dark:data-[p-checked=true]:bg-surface-800 dark:data-[p-checked=true]:text-surface-0";

const PASSWORD_TOGGLE =
  '[data-pc-section="maskicon"],[data-pc-section="unmaskicon"]';

// PrimeVue renders the reveal toggle as a bare clickable icon; make it a
// keyboard-operable button and keep focus on it when the icon swaps.
function passwordToggle(label: string) {
  return {
    class:
      "absolute right-3 top-1/2 -translate-y-1/2 cursor-pointer rounded-sm text-muted-color transition-colors outline-none hover:text-surface-600 focus-visible:ring-2 focus-visible:ring-primary-500/40 dark:hover:text-surface-300",
    role: "button",
    tabindex: 0,
    // The icon component hides itself from assistive tech; as a control it must not be.
    "aria-hidden": "false",
    "aria-label": label,
    onKeydown(e: KeyboardEvent) {
      if (e.key !== "Enter" && e.key !== " ") return;
      e.preventDefault();
      const icon = e.currentTarget as Element;
      const root = icon.parentElement;
      icon.dispatchEvent(new MouseEvent("click", { bubbles: true }));
      requestAnimationFrame(() =>
        root?.querySelector<HTMLElement | SVGElement>(PASSWORD_TOGGLE)?.focus(),
      );
    },
  };
}

// PrimeVue's list overlays keep focus in with empty sentinel spans that are
// focusable yet aria-hidden, which hides a focus target from assistive tech
// (axe aria-hidden-focus). They hold no content and hand focus on at once, so
// they stay focusable and lose only aria-hidden.
const focusSentinel = { "aria-hidden": undefined };

// A local pcToggleButton pass-through replaces the preset's option classes, so
// SelectButtons with text options build theirs from this to keep hover and
// checked styles.
export function segmentTextOption(extra = ""): string {
  return cn(segmentOption, "w-auto px-2 text-xs font-medium", extra);
}

const stepperButton =
  "inline-flex w-9 shrink-0 cursor-pointer items-center justify-center rounded-md border border-surface-300 text-surface-600 outline-none transition-colors hover:bg-surface-100 focus-visible:ring-2 focus-visible:ring-primary-500/40 disabled:pointer-events-none disabled:opacity-40 dark:border-surface-700 dark:text-surface-300 dark:hover:bg-surface-800";
const buttonSize = {
  small: "px-2.5 py-1.5 text-xs",
  normal: "px-3 py-1.5",
  large: "px-4 py-2 text-base",
};
// Icon-only buttons square themselves via symmetric padding around the icon, so
// they track the matching text-button height per size without hand-set w/h.
const iconButtonSize = {
  small: "p-1.5",
  normal: "p-2",
  large: "p-3",
};
const buttonSolid = {
  primary:
    "bg-primary-600 text-white shadow-sm hover:bg-primary-700 active:bg-primary-800",
  secondary:
    "border border-surface-300 bg-surface-0 text-surface-700 shadow-sm hover:bg-surface-100 active:bg-surface-200 dark:border-surface-700 dark:bg-surface-950 dark:text-surface-200 dark:hover:bg-surface-800 dark:active:bg-surface-700",
  success:
    "bg-emerald-700 text-white shadow-sm hover:bg-emerald-800 active:bg-emerald-900",
  info: "bg-sky-700 text-white shadow-sm hover:bg-sky-800 active:bg-sky-900",
  warn: "bg-amber-700 text-white shadow-sm hover:bg-amber-800 active:bg-amber-900",
  help: "bg-violet-600 text-white shadow-sm hover:bg-violet-700 active:bg-violet-800",
  danger:
    "bg-rose-600 text-white shadow-sm hover:bg-rose-700 active:bg-rose-800",
  contrast:
    "bg-surface-900 text-white shadow-sm hover:bg-surface-800 active:bg-surface-700 dark:bg-surface-100 dark:text-surface-950 dark:hover:bg-surface-200 dark:active:bg-surface-300",
};
const buttonText = {
  primary:
    "text-primary-700 hover:bg-primary-50 active:bg-primary-100 dark:text-primary-300 dark:hover:bg-primary-500/10 dark:active:bg-primary-500/20",
  secondary:
    "text-surface-600 hover:bg-surface-100 active:bg-surface-200 dark:text-surface-300 dark:hover:bg-surface-800 dark:active:bg-surface-700",
  success:
    "text-emerald-700 hover:bg-emerald-50 active:bg-emerald-100 dark:text-emerald-300 dark:hover:bg-emerald-500/10 dark:active:bg-emerald-500/20",
  info: "text-sky-700 hover:bg-sky-50 active:bg-sky-100 dark:text-sky-300 dark:hover:bg-sky-500/10 dark:active:bg-sky-500/20",
  warn: "text-amber-700 hover:bg-amber-50 active:bg-amber-100 dark:text-amber-300 dark:hover:bg-amber-500/10 dark:active:bg-amber-500/20",
  help: "text-violet-700 hover:bg-violet-50 active:bg-violet-100 dark:text-violet-300 dark:hover:bg-violet-500/10 dark:active:bg-violet-500/20",
  danger:
    "text-rose-700 hover:bg-rose-50 active:bg-rose-100 dark:text-rose-300 dark:hover:bg-rose-500/10 dark:active:bg-rose-500/20",
  contrast:
    "text-surface-900 hover:bg-surface-100 active:bg-surface-200 dark:text-surface-100 dark:hover:bg-surface-800 dark:active:bg-surface-700",
};
const buttonOutlined = {
  primary:
    "border border-primary-300 text-primary-700 hover:bg-primary-50 active:bg-primary-100 dark:border-primary-700 dark:text-primary-300 dark:hover:bg-primary-500/10 dark:active:bg-primary-500/20",
  secondary:
    "border border-surface-300 text-surface-700 hover:bg-surface-100 active:bg-surface-200 dark:border-surface-700 dark:text-surface-200 dark:hover:bg-surface-800 dark:active:bg-surface-700",
  success:
    "border border-emerald-300 text-emerald-700 hover:bg-emerald-50 active:bg-emerald-100 dark:border-emerald-700 dark:text-emerald-300 dark:hover:bg-emerald-500/10 dark:active:bg-emerald-500/20",
  info: "border border-sky-300 text-sky-700 hover:bg-sky-50 active:bg-sky-100 dark:border-sky-700 dark:text-sky-300 dark:hover:bg-sky-500/10 dark:active:bg-sky-500/20",
  warn: "border border-amber-300 text-amber-700 hover:bg-amber-50 active:bg-amber-100 dark:border-amber-700 dark:text-amber-300 dark:hover:bg-amber-500/10 dark:active:bg-amber-500/20",
  help: "border border-violet-300 text-violet-700 hover:bg-violet-50 active:bg-violet-100 dark:border-violet-700 dark:text-violet-300 dark:hover:bg-violet-500/10 dark:active:bg-violet-500/20",
  danger:
    "border border-rose-300 text-rose-700 hover:bg-rose-50 active:bg-rose-100 dark:border-rose-700 dark:text-rose-300 dark:hover:bg-rose-500/10 dark:active:bg-rose-500/20",
  contrast:
    "border border-surface-600 text-surface-900 hover:bg-surface-100 active:bg-surface-200 dark:border-surface-400 dark:text-surface-100 dark:hover:bg-surface-800 dark:active:bg-surface-700",
};

type ButtonTone = keyof typeof buttonSolid;
type ButtonProps = ButtonPassThroughMethodOptions<unknown>["props"];

const buttonTones = [
  "secondary",
  "success",
  "info",
  "warn",
  "help",
  "danger",
  "contrast",
] as const;

function buttonTone(severity: ButtonProps["severity"]): ButtonTone {
  return (buttonTones as readonly string[]).includes(severity ?? "")
    ? (severity as ButtonTone)
    : "primary";
}

function buttonSizeClass(size: ButtonProps["size"]): string {
  switch (size) {
    case "small":
      return buttonSize.small;
    case "large":
      return buttonSize.large;
    default:
      return buttonSize.normal;
  }
}

function buttonShapeClass(rounded: ButtonProps["rounded"]): string {
  return rounded ? "rounded-full" : "rounded-md";
}

function buttonRoot(options: ButtonPassThroughMethodOptions<unknown>): string {
  const props = options.props;
  // PrimeVue marks a button icon-only when it has an icon (via the `icon` prop or
  // `#icon` slot) and no label — then it gets symmetric padding instead of the
  // horizontal text padding, so a square shape falls out without manual sizing.
  const iconOnly =
    Boolean((options.instance as { hasIcon?: unknown } | undefined)?.hasIcon) &&
    !props.label;
  const tone = buttonTone(props.severity);
  const size = iconOnly
    ? iconButtonSize[sizeKey({ props })]
    : buttonSizeClass(props.size);
  const shape = buttonShapeClass(props.rounded);
  const width = props.fluid && "w-full";
  const variant = props.variant;
  if (props.link || variant === "link") {
    return cn(
      buttonBase,
      shape,
      width,
      "px-0 py-0 text-primary-700 hover:text-primary-800 hover:underline dark:text-primary-300 dark:hover:text-primary-200",
    );
  }
  if (props.text || variant === "text") {
    return cn(buttonBase, shape, width, size, buttonText[tone]);
  }
  if (props.outlined || variant === "outlined") {
    return cn(buttonBase, shape, width, size, buttonOutlined[tone]);
  }
  return cn(buttonBase, shape, width, size, buttonSolid[tone]);
}

// Small secondary button, for components (e.g. FileUpload's basic button) that
// can't take a `size` prop directly — pass it through their pass-through root.
export const smallSecondaryButtonClass = cn(
  buttonBase,
  buttonSize.small,
  buttonSolid.secondary,
  "cursor-pointer",
);

// A sortable column heading in a custom list: flat text that keeps the
// button focus ring.
export const columnHeaderButtonClass = cn(
  buttonBase,
  "shrink-0 cursor-pointer gap-1 rounded px-0 py-0.5 text-xs text-surface-500 hover:text-surface-800 dark:text-surface-400 dark:hover:text-surface-100",
);

const overlay =
  "mt-1.5 origin-top overflow-hidden rounded-lg border border-surface-200 bg-surface-0 p-1 shadow-lg ring-1 ring-surface-950/5 dark:border-surface-700 dark:bg-surface-900 dark:ring-surface-0/5";
const selectOverlay = cn(overlay, "p-0");
// Background follows the focused/hovered row; the selected row is marked by a
// trailing check (.shell-select-option in style.css) plus primary text.
const option =
  "shell-select-option cursor-pointer truncate rounded-md py-1.5 pl-2.5 pr-8 text-sm text-surface-700 transition-colors data-[p-focused=true]:bg-surface-100 data-[p-selected=true]:font-medium data-[p-selected=true]:text-primary-700 dark:text-surface-200 dark:data-[p-focused=true]:bg-surface-800 dark:data-[p-selected=true]:text-primary-300";
// An overlay option's name comes from what it shows: PrimeVue labels it with
// the option label alone, which an option template showing more contradicts
// (axe label-content-name-mismatch).
const selectOption = { class: option, "aria-label": undefined };
// The listbox scrolls, not its wrapper: a scrolling combobox popup is
// reachable from the combobox, so the keyboard can scroll it, while a
// scrolling wrapper is a region axe asks to be focusable.
const selectListContainer = "flex max-h-60 flex-col p-1";
const selectList = "min-h-0 overflow-auto outline-none";
// A virtual scroller cannot hand its scrolling to the listbox, so it is the
// region; it joins the tab order for axe, yet stays out of the overlay's own
// focus cycle, so Tab still picks the focused option and closes the popup.
const selectVirtualScroller = {
  root: { tabindex: 0, "data-p-hidden-focusable": "true" },
};
const selectFilterHeader =
  "border-b border-surface-200 p-2 dark:border-surface-800";
const selectFilterContainer = "relative flex w-full min-w-0 items-center";
const selectFilterInput = searchInputClass;
const selectFilterIconContainer =
  "pointer-events-none absolute inset-y-0 left-3 flex items-center justify-center text-muted-color";
const selectFilterIcon = "h-4 w-4";
const overlayTransition = {
  enterFromClass: "opacity-0 scale-95",
  enterActiveClass: "transition duration-100 ease-out",
  enterToClass: "opacity-100 scale-100",
  leaveActiveClass: "transition duration-75 ease-in",
  leaveToClass: "opacity-0",
};

const dialogMask =
  "pointer-events-auto fixed inset-0 flex items-center justify-center bg-surface-950/50 p-4 backdrop-blur-sm";
const dialogHeader =
  "flex shrink-0 items-center justify-between gap-3 border-b border-surface-200 px-5 py-3.5 dark:border-surface-800";
const dialogTitle =
  "min-w-0 flex-1 truncate text-base font-semibold tracking-tight text-surface-900 dark:text-surface-0";
const dialogContent = {
  class: "min-h-0 overflow-auto p-5",
  tabindex: "-1",
  "data-shell-dialog-content": "",
};
// A dialog whose body is read-only text and may scroll (nothing inside takes
// focus) must be a named, focusable region so the keyboard can scroll it.
export function dialogScrollRegion(label: string) {
  return {
    ...dialogContent,
    tabindex: "0",
    role: "region",
    "aria-label": label,
  };
}
const dialogFooter =
  "flex shrink-0 items-center justify-end gap-2 border-t border-surface-200 px-5 py-3.5 dark:border-surface-800";
// A form dialog opens on its first field; any other dialog opens on its
// content region, never on Close.
const DIALOG_FIELD = [
  "input:not([disabled]):not([type=hidden]):not([readonly])",
  "textarea:not([disabled]):not([readonly])",
  '[role="combobox"]:not([aria-disabled="true"])',
].join(",");
function focusDialogContentWhenHeaderIconFocused(el: Element): void {
  const active = document.activeElement as HTMLElement | null;
  if (
    !active ||
    !el.contains(active) ||
    active.getAttribute("data-pc-group-section") !== "headericon"
  ) {
    return;
  }
  const content = el.querySelector<HTMLElement>("[data-shell-dialog-content]");
  const field = content?.querySelector<HTMLElement>(DIALOG_FIELD);
  (field ?? content)?.focus({ preventScroll: true });
}
const dialogTransition = {
  onBeforeEnter(el: Element) {
    const mask = el.parentElement;
    mask?.classList.remove("shell-dialog-mask-leave-active");
    mask?.classList.add("shell-dialog-mask-enter-active");
  },
  onAfterEnter(el: Element) {
    const mask = el.parentElement;
    mask?.classList.remove("shell-dialog-mask-enter-active");
    focusDialogContentWhenHeaderIconFocused(el);
  },
  onBeforeLeave(el: Element) {
    const mask = el.parentElement;
    mask?.classList.remove("shell-dialog-mask-enter-active");
    mask?.classList.add("shell-dialog-mask-leave-active");
  },
  onAfterLeave(el: Element) {
    const mask = el.parentElement;
    mask?.classList.remove("shell-dialog-mask-leave-active");
  },
  enterActiveClass: "shell-dialog-enter-active",
  leaveActiveClass: "shell-dialog-leave-active",
};

// The native input of a checkbox, radio or switch is transparent over its
// drawn box, so the box shows the keyboard focus ring.
const peerFocusRing =
  "peer-focus-visible:ring-2 peer-focus-visible:ring-primary-500 peer-focus-visible:ring-offset-2 peer-focus-visible:ring-offset-surface-0 dark:peer-focus-visible:ring-offset-surface-900";

// PrimeVue sets aria-level on every menu item, which ARIA does not allow on
// menuitem, and names it by aria-label, its label alone, though an item can
// also show its shortcut and the name must hold all the visible text. The
// pass-through runs after both, so undefined drops them and the item is named
// by its content.
const menuItem = {
  class:
    "relative data-[p-disabled=true]:pointer-events-none data-[p-disabled=true]:opacity-40 [&[data-p-focused=true]>div]:bg-surface-100 dark:[&[data-p-focused=true]>div]:bg-surface-800",
  "aria-level": undefined,
  "aria-label": undefined,
};

// PrimeVue marks a partly checked box on its root only (data-p-indeterminate),
// so the box reads the state through a named group: filled like a checked box,
// which clears 3:1 against the surface in both themes.
export const checkbox = {
  root: "group/checkbox relative inline-flex h-4 w-4 shrink-0",
  input: "peer absolute inset-0 cursor-pointer opacity-0",
  box: cn(
    peerFocusRing,
    "flex h-4 w-4 items-center justify-center rounded border border-surface-500 bg-surface-0 transition-colors hover:border-surface-600 dark:border-surface-500 dark:bg-surface-950 dark:hover:border-surface-400 data-[p~=checked]:border-primary-500 data-[p~=checked]:bg-primary-500 data-[p~=checked]:text-white data-[p~=checked]:hover:border-primary-600 data-[p~=checked]:hover:bg-primary-600 dark:data-[p~=checked]:border-primary-500 dark:data-[p~=checked]:bg-primary-500 dark:data-[p~=checked]:hover:border-primary-600 dark:data-[p~=checked]:hover:bg-primary-600 group-data-[p-indeterminate=true]/checkbox:border-primary-500 group-data-[p-indeterminate=true]/checkbox:bg-primary-500 group-data-[p-indeterminate=true]/checkbox:hover:border-primary-600 group-data-[p-indeterminate=true]/checkbox:hover:bg-primary-600",
  ),
  icon: "h-3 w-3 text-white",
};

const radioButton = {
  root: "relative inline-flex h-4 w-4 shrink-0",
  input: "peer absolute inset-0 cursor-pointer opacity-0",
  box: cn(
    peerFocusRing,
    "flex h-4 w-4 items-center justify-center rounded-full border border-surface-500 bg-surface-0 transition-colors hover:border-surface-600 dark:border-surface-500 dark:bg-surface-950 dark:hover:border-surface-400 data-[p~=checked]:border-primary-500 data-[p~=checked]:bg-primary-500 data-[p~=checked]:hover:border-primary-600 data-[p~=checked]:hover:bg-primary-600 dark:data-[p~=checked]:border-primary-500 dark:data-[p~=checked]:bg-primary-500 dark:data-[p~=checked]:hover:border-primary-600 dark:data-[p~=checked]:hover:bg-primary-600",
  ),
  icon: "h-2 w-2 rounded-full bg-white",
};

type SeverityOptions = { props?: { severity?: string } };

const severitySurface: Record<string, string> = {
  success:
    "border-emerald-500/30 bg-emerald-50 text-emerald-800 dark:bg-emerald-950/60 dark:text-emerald-200",
  info: "border-sky-500/30 bg-sky-50 text-sky-800 dark:bg-sky-950/60 dark:text-sky-200",
  warn: "border-amber-500/30 bg-amber-50 text-amber-800 dark:bg-amber-950/60 dark:text-amber-200",
  error:
    "border-rose-500/30 bg-rose-50 text-rose-800 dark:bg-rose-950/60 dark:text-rose-200",
  danger:
    "border-rose-500/30 bg-rose-50 text-rose-800 dark:bg-rose-950/60 dark:text-rose-200",
  secondary:
    "border-surface-300 bg-surface-100 text-surface-700 dark:border-surface-700 dark:bg-surface-800 dark:text-surface-200",
  contrast:
    "border-surface-900 bg-surface-900 text-white dark:border-surface-100 dark:bg-surface-100 dark:text-surface-950",
};

function severitySurfaceClass(options: SeverityOptions): string {
  return severitySurface[options.props?.severity ?? ""] ?? severitySurface.info;
}

// Value badges (status pills, tags) share one palette so a state reads the same
// in a table cell, a detail field and a detail header.
export const badgeSeverityClass: Record<string, string> = {
  success:
    "bg-emerald-100 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300",
  warn: "bg-amber-100 text-amber-700 dark:bg-amber-500/15 dark:text-amber-300",
  danger: "bg-rose-100 text-rose-700 dark:bg-rose-500/15 dark:text-rose-300",
  info: "bg-sky-100 text-sky-700 dark:bg-sky-500/15 dark:text-sky-300",
  secondary:
    "bg-surface-100 text-surface-600 dark:bg-surface-800 dark:text-surface-300",
  contrast:
    "bg-surface-900 text-white dark:bg-surface-100 dark:text-surface-950",
};

function tagRoot(
  options: SeverityOptions & { props?: { rounded?: boolean } },
): string {
  return cn(
    "inline-flex max-w-full min-w-0 items-center gap-1 px-2 py-0.5 align-bottom text-xs font-medium",
    options.props?.rounded ? "rounded-full" : "rounded",
    badgeSeverityClass[options.props?.severity ?? ""] ??
      badgeSeverityClass.info,
  );
}

function messageRoot(options: SeverityOptions): string {
  return cn(
    "flex items-start gap-2 rounded-md border px-3 py-2 text-sm",
    severitySurfaceClass(options),
  );
}

const paginatorButton =
  "inline-flex h-8 min-w-8 cursor-pointer items-center justify-center rounded-md px-2 text-sm text-surface-600 transition-colors hover:bg-surface-100 disabled:pointer-events-none disabled:opacity-40 data-[p-active=true]:bg-primary-600 data-[p-active=true]:font-medium data-[p-active=true]:text-white data-[p-active=true]:hover:bg-primary-700 dark:text-surface-300 dark:hover:bg-surface-800 dark:data-[p-active=true]:bg-primary-500 dark:data-[p-active=true]:text-white dark:data-[p-active=true]:hover:bg-primary-400";
// The bar under a grid: its paginator, or what stands in for one.
// A search or filter match marked inside text (logs, grid cells).
export const matchMark =
  "rounded-sm bg-yellow-300/80 text-inherit dark:bg-yellow-500/40";

export const gridFooterClass =
  "flex flex-wrap items-center justify-end gap-2 border-t border-surface-200 bg-surface-0 px-3 py-2 dark:border-surface-800 dark:bg-surface-950";
const paginator = {
  root: {
    class: gridFooterClass,
    [BOTTOM_DOCK_ATTR]: "",
  },
  content: "flex flex-wrap items-center gap-1",
  pages: "flex items-center gap-1",
  first: paginatorButton,
  prev: paginatorButton,
  next: paginatorButton,
  last: paginatorButton,
  page: paginatorButton,
  firstIcon: "h-4 w-4",
  prevIcon: "h-4 w-4",
  nextIcon: "h-4 w-4",
  lastIcon: "h-4 w-4",
  current: "px-2 text-xs text-muted-color",
  pcRowPerPageDropdown: {
    root: cn(
      "flex min-w-20 items-center justify-between text-sm transition duration-150",
      fieldSurface,
      focusWithinRing,
    ),
    label:
      "min-w-0 flex-1 truncate px-2.5 py-1.5 text-left text-surface-800 dark:text-surface-100",
    dropdown: "shrink-0 px-2 text-muted-color",
    overlay,
    transition: overlayTransition,
    listContainer: selectListContainer,
    list: selectList,
    option,
  },
};

// Table classes shared by PrimeVue DataTable and the grid TablePanel renders
// itself, so both look the same.
export const gridClasses = {
  root: "relative flex h-full flex-col overflow-hidden rounded-md border border-surface-200 bg-surface-0 text-sm dark:border-surface-800 dark:bg-surface-950",
  mask: "absolute inset-0 z-20 flex items-center justify-center bg-surface-0/70 backdrop-blur-[1px] dark:bg-surface-950/70",
  tableContainer:
    "thin-scrollbar min-h-0 flex-1 overflow-auto focus-visible:ring-2 focus-visible:ring-primary-500/35 focus-visible:outline-none focus-visible:ring-inset",
  table: "w-max min-w-full border-collapse",
  thead:
    "sticky top-0 z-10 bg-surface-50/95 backdrop-blur dark:bg-surface-900/95",
  // The inset rule belongs to the sticky cell; a collapsed `border-b` is owned
  // by the table and scrolls away from under a sticky thead. Padding reads
  // grid variables so a grid can switch density; pinned cells (data-sticky)
  // are sticky and opaque.
  headerCell:
    "border-b border-surface-200 px-[var(--grid-px,1rem)] py-[var(--grid-head-py,0.625rem)] text-left font-medium text-surface-500 shadow-[inset_0_-1px_0_var(--p-surface-200)] data-[sticky]:sticky data-[sticky]:z-[2] data-[sticky]:bg-surface-50 dark:border-surface-800 dark:text-surface-400 dark:shadow-[inset_0_-1px_0_var(--p-surface-800)] dark:data-[sticky]:bg-surface-900",
  bodyCell:
    "border-b border-surface-100 px-[var(--grid-px,1rem)] py-[var(--grid-py,0.5rem)] text-surface-700 outline-none focus-visible:shadow-[inset_0_0_0_2px_var(--p-primary-500)] data-[in-range=true]:bg-primary-50 data-[sticky]:sticky data-[sticky]:z-[1] data-[sticky]:bg-surface-0 group-hover/row:data-[sticky]:bg-surface-50 dark:border-surface-800/60 dark:text-surface-200 dark:data-[in-range=true]:bg-primary-500/15 dark:data-[sticky]:bg-surface-950 dark:group-hover/row:data-[sticky]:bg-surface-800",
  columnHeaderContent: "flex items-center gap-1",
  sortIcon: "h-3.5 w-3.5 text-surface-400",
  bodyRow:
    "group/row cursor-pointer outline-none transition-colors hover:bg-surface-50 focus-visible:bg-primary-50/70 focus-visible:ring-1 focus-visible:ring-inset focus-visible:ring-primary-500 data-[p-selected=true]:bg-primary-50/70 dark:hover:bg-surface-800 dark:focus-visible:bg-primary-500/15 dark:data-[p-selected=true]:bg-primary-500/10",
  emptyMessageCell: "px-4 py-6 text-center text-muted-color",
  // The grid's own empty row: the message stays in view, centred in it, when
  // the columns scroll sideways.
  gridEmptyCell: "p-0 text-muted-color",
  gridEmptyMessage:
    "sticky left-0 w-[var(--grid-view-w,100%)] px-4 py-6 text-center",
} as const;

export const primeVuePassthrough = {
  inputtext: {
    // Search inputs keep only the app's own clear button, never the native one.
    root: (o: SizedOptions) =>
      cn(
        inputBaseNoPad,
        fieldSize[sizeKey(o)],
        "[&::-webkit-search-cancel-button]:appearance-none",
      ),
  },
  breadcrumb: {
    root: "w-full",
    list: "flex flex-wrap items-center gap-1 text-sm",
    item: "inline-flex items-center",
    separator:
      "mx-0.5 inline-flex items-center text-surface-300 dark:text-surface-600",
  },
  chart: { root: "relative h-full w-full" },
  textarea: { root: cn(inputBase, "min-h-20 font-mono") },
  inputnumber: {
    root: "flex w-full items-stretch gap-1.5",
    pcInputText: { root: cn(inputBase, "min-w-0 flex-1") },
    incrementButton: stepperButton,
    decrementButton: stepperButton,
  },
  password: {
    root: "relative block w-full",
    pcInputText: {
      root: (o: { parent?: { props?: { feedback?: boolean } } }) => ({
        class: cn(inputBase, "pr-9"),
        // Without the strength overlay there is no popup to announce, and
        // aria-expanded is not allowed on a password input.
        ...(o.parent?.props?.feedback
          ? {}
          : { "aria-expanded": undefined, "aria-haspopup": undefined }),
      }),
    },
    maskIcon: passwordToggle("Hide password"),
    unmaskIcon: passwordToggle("Show password"),
  },

  select: {
    hiddenFirstFocusableEl: focusSentinel,
    hiddenLastFocusableEl: focusSentinel,
    root: (o: SizedOptions) =>
      cn(
        "flex w-full min-w-0 items-center justify-between transition duration-150",
        fieldText[sizeKey(o)],
        fieldSurface,
        focusWithinRing,
      ),
    label: (o: SizedOptions) =>
      cn(
        "min-w-0 flex-1 truncate text-left text-surface-800 dark:text-surface-100",
        fieldSize[sizeKey(o)],
      ),
    dropdown: "shrink-0 px-2 text-muted-color",
    loadingIcon: "h-4 w-4 animate-spin",
    overlay: selectOverlay,
    transition: overlayTransition,
    header: selectFilterHeader,
    listContainer: selectListContainer,
    list: selectList,
    virtualScroller: selectVirtualScroller,
    option: selectOption,
    pcFilterContainer: { root: selectFilterContainer },
    pcFilter: { root: selectFilterInput },
    pcFilterIconContainer: { root: selectFilterIconContainer },
    filterIcon: selectFilterIcon,
    emptyMessage: "px-3 py-2 text-sm text-muted-color",
  },

  listbox: {
    hiddenFirstFocusableEl: focusSentinel,
    hiddenLastFocusableEl: focusSentinel,
    root: "flex min-h-0 flex-col rounded-md border border-surface-200 bg-surface-0 text-sm outline-none dark:border-surface-800 dark:bg-surface-950",
    listContainer: "min-h-0 overflow-auto p-1",
    list: "flex flex-col gap-0.5 outline-none",
    option:
      "cursor-pointer rounded-md px-2.5 py-1.5 text-surface-700 transition-colors data-[p-focused=true]:bg-surface-100 data-[p-selected=true]:bg-primary-50 data-[p-selected=true]:text-primary-800 dark:text-surface-200 dark:data-[p-focused=true]:bg-surface-800 dark:data-[p-selected=true]:bg-primary-500/15 dark:data-[p-selected=true]:text-primary-200",
    emptyMessage: "px-3 py-6 text-center text-sm text-surface-400",
  },

  checkbox,
  radiobutton: radioButton,
  multiselect: {
    hiddenFirstFocusableEl: focusSentinel,
    hiddenLastFocusableEl: focusSentinel,
    root: (o: SizedOptions) =>
      cn(
        "flex w-full items-center justify-between transition duration-150",
        fieldText[sizeKey(o)],
        fieldSurface,
        focusWithinRing,
      ),
    labelContainer: "min-w-0 flex-1 overflow-hidden",
    label: (o: SizedOptions) =>
      cn(
        "flex flex-wrap items-center gap-1.5 px-2 text-left text-muted-color",
        sizeKey(o) === "small" ? "min-h-7 py-0.5" : "min-h-9 py-1.5",
      ),
    dropdown: "shrink-0 px-2 text-muted-color",
    loadingIcon: "h-4 w-4 animate-spin",
    overlay: selectOverlay,
    transition: overlayTransition,
    header: cn(selectFilterHeader, "flex items-center gap-2"),
    pcHeaderCheckbox: checkbox,
    pcFilterContainer: { root: cn(selectFilterContainer, "flex-1") },
    pcFilter: { root: selectFilterInput },
    pcFilterIconContainer: { root: selectFilterIconContainer },
    filterIcon: selectFilterIcon,
    listContainer: selectListContainer,
    list: selectList,
    virtualScroller: selectVirtualScroller,
    option: {
      class:
        "flex cursor-pointer items-center gap-2.5 rounded-md px-2.5 py-1.5 text-sm text-surface-700 transition-colors data-[p-focused=true]:bg-surface-100 dark:text-surface-200 dark:data-[p-focused=true]:bg-surface-800",
      "aria-label": undefined,
    },
    optionLabel: "min-w-0 flex-1 truncate",
    // The option itself is the selectable control (aria-selected); its
    // checkbox only draws that state, so it stays out of focus and the
    // accessibility tree, and a click on it lands on the option.
    pcOptionCheckbox: {
      ...checkbox,
      root: { class: checkbox.root, inert: true },
    },
    emptyMessage: "px-3 py-2 text-sm text-muted-color",
    pcChip: {
      root: "inline-flex items-center gap-1 rounded bg-surface-100 py-0.5 pl-2 pr-1 text-xs text-surface-700 dark:bg-surface-800 dark:text-surface-200",
      removeIcon:
        "h-3.5 w-3.5 cursor-pointer text-muted-color transition-colors hover:text-surface-700 dark:hover:text-surface-200",
    },
  },

  autocomplete: {
    root: "relative block w-full",
    pcInputText: { root: inputBase },
    inputMultiple: cn(
      "flex min-h-9 w-full min-w-0 flex-wrap items-center gap-1.5 px-2 py-1 text-sm transition duration-150",
      fieldSurface,
      focusWithinRing,
    ),
    chipItem: "min-w-0",
    inputChip: "min-w-16 flex-1",
    input:
      "w-full min-w-16 bg-transparent px-0.5 py-1 text-sm text-surface-800 outline-none placeholder:text-surface-400 dark:placeholder:text-surface-500 dark:text-surface-100",
    // PrimeVue renders this toggle without a name. Named after its field: an
    // aria-label is reused, and a label referenced by aria-labelledby (which
    // a <label for> cannot be) is joined after the button's own text.
    dropdown: (o: {
      props?: { ariaLabel?: string; ariaLabelledby?: string; inputId?: string };
    }) => {
      const p = o.props ?? {};
      const base = {
        class:
          "absolute right-0 top-0 flex h-full items-center px-2 text-muted-color",
      };
      if (p.ariaLabel) {
        return { ...base, "aria-label": `Show ${p.ariaLabel} suggestions` };
      }
      if (p.ariaLabelledby && p.inputId) {
        const id = `${p.inputId}-suggestions`;
        return {
          ...base,
          id,
          "aria-label": "Show suggestions for",
          "aria-labelledby": `${id} ${p.ariaLabelledby}`,
        };
      }
      return { ...base, "aria-label": "Show suggestions" };
    },
    loader:
      "absolute right-2 top-1/2 h-4 w-4 -translate-y-1/2 animate-spin text-muted-color data-[p-has-dropdown=true]:right-8",
    overlay,
    transition: overlayTransition,
    listContainer: selectListContainer,
    list: selectList,
    virtualScroller: selectVirtualScroller,
    option: selectOption,
    optionLabel: "min-w-0 flex-1 truncate",
    emptyMessage: "px-3 py-2 text-sm text-muted-color",
    pcChip: {
      root: "inline-flex max-w-full items-center gap-1 rounded bg-surface-100 py-0.5 pl-2 pr-1 text-xs text-surface-700 dark:bg-surface-800 dark:text-surface-200 data-[p-focused=true]:ring-2 data-[p-focused=true]:ring-primary-500/40",
      label: "min-w-0 truncate",
      removeIcon:
        "h-3.5 w-3.5 shrink-0 cursor-pointer text-muted-color transition-colors hover:text-surface-700 dark:hover:text-surface-200",
    },
  },

  fileupload: {
    root: "inline-flex items-center",
    // The choose button is the control; the native input only receives files.
    input: { class: "sr-only", tabindex: "-1", "aria-hidden": "true" },
    basicContent: "inline-flex items-center gap-2",
    pcChooseButton: {
      root: cn(
        buttonBase,
        buttonSize.normal,
        buttonSolid.secondary,
        "cursor-pointer",
      ),
    },
  },

  progressbar: {
    root: "relative block min-w-0 max-w-full overflow-hidden rounded-full bg-surface-200 dark:bg-surface-800",
    value:
      "h-full min-w-0 max-w-full rounded-full bg-primary-500 transition-[width] duration-150",
    label: "hidden",
  },

  tree: {
    root: {
      class: "overflow-y-auto p-2 text-sm",
      onKeydownCapture: onTreeKeydownCapture,
    },
    // An item is named from its own row, the way the tree pattern expects.
    // Tree's own aria-label repeats the bare label, which axe rejects once an
    // expanded item's visible text takes in its children; browsers leave the
    // nested group out of a name from content.
    node: { "aria-label": undefined },
    nodeContent:
      "mx-1 my-px flex cursor-pointer items-center gap-1.5 rounded-md px-2 py-1.5 transition-colors hover:bg-surface-100 data-[p-selected=true]:bg-primary-50 data-[p-selected=true]:text-primary-700 dark:hover:bg-surface-800 dark:data-[p-selected=true]:bg-primary-500/10 dark:data-[p-selected=true]:text-primary-200",
    // Pointer-only: it is out of the tab order and the treeitem owns
    // aria-expanded, so it stays out of the item's name.
    nodeToggleButton: {
      class:
        "flex h-5 w-5 shrink-0 items-center justify-center rounded text-muted-color transition-colors hover:bg-surface-200 hover:text-surface-700 data-[p-leaf=true]:invisible dark:hover:bg-surface-700 dark:hover:text-surface-100",
      "aria-hidden": "true",
    },
    nodeLabel: "flex-1 truncate text-surface-700 dark:text-surface-200",
    nodeChildren: "pl-3",
  },

  // The content element is styled in style.css: VirtualScroller exposes its class
  // through the content slot rather than the pass-through preset.
  virtualscroller: {
    root: "thin-scrollbar relative overflow-auto",
    spacer:
      "pointer-events-none absolute top-0 left-0 h-px w-px origin-top-left",
  },

  timeline: {
    root: "flex flex-col",
    event: "flex min-h-16",
    eventOpposite:
      "w-36 min-w-0 max-w-48 shrink pr-4 text-right text-xs text-muted-color",
    eventSeparator: "flex shrink-0 flex-col items-center",
    eventMarker:
      "z-10 flex h-6 w-6 items-center justify-center rounded-full border border-surface-300 bg-surface-0 text-surface-500 dark:border-surface-700 dark:bg-surface-950 dark:text-surface-300",
    eventConnector: "w-px flex-1 bg-surface-200 dark:bg-surface-800",
    eventContent: "min-w-0 flex-1 pb-5 pl-4",
  },

  splitter: {
    root: ({ props }: { props?: { layout?: string } }) =>
      cn(
        "flex h-full border-0 bg-surface-0 dark:bg-surface-950",
        props?.layout === "vertical" ? "flex-col" : "flex-row",
      ),
    gutter:
      "flex shrink-0 items-center justify-center bg-surface-200 transition-colors hover:bg-primary-300 dark:bg-surface-800 dark:hover:bg-primary-700",
    // PrimeVue sizes the handle (not the gutter) to gutterSize along the split
    // axis; a fixed cross length keeps it a short grip in both orientations.
    gutterHandle: ({ props }: { props?: { layout?: string } }) =>
      cn(
        "rounded-full bg-surface-400 dark:bg-surface-600",
        props?.layout === "vertical" ? "w-6" : "h-6",
      ),
  },

  splitterpanel: {
    root: "min-h-0 overflow-hidden",
  },

  directives: {
    tooltip: {
      root: "pointer-events-none absolute isolate z-[1100] max-w-xs",
      text: "relative z-10 rounded-md bg-surface-950 px-2 py-1 text-xs font-medium text-surface-0 shadow-lg ring-1 ring-surface-0/10 dark:bg-surface-100 dark:text-surface-950 dark:ring-surface-950/10",
      arrow:
        "absolute z-0 h-2 w-2 rotate-45 bg-surface-950 dark:bg-surface-100",
    },
  },

  slider: {
    root: "relative h-5 w-full before:absolute before:left-0 before:top-1/2 before:h-1 before:w-full before:-translate-y-1/2 before:rounded-full before:bg-surface-200 dark:before:bg-surface-700",
    range: "absolute top-1/2 h-1 -translate-y-1/2 rounded-full bg-primary-500",
    handle:
      "absolute top-1/2 h-4 w-4 -translate-y-1/2 rounded-full border-2 border-primary-500 bg-surface-0 shadow-sm outline-none transition-shadow focus-visible:ring-2 focus-visible:ring-primary-500/40 dark:bg-surface-950",
  },

  toggleswitch: {
    root: "relative inline-flex h-5 w-9 cursor-pointer",
    input: "peer absolute inset-0 z-10 cursor-pointer opacity-0",
    slider: cn(
      peerFocusRing,
      "absolute inset-0 rounded-full bg-surface-300 transition-colors before:absolute before:left-0.5 before:top-0.5 before:h-4 before:w-4 before:rounded-full before:bg-white before:transition-transform hover:bg-surface-400 data-[p~=checked]:bg-primary-500 data-[p~=checked]:before:translate-x-4 data-[p~=checked]:hover:bg-primary-600 dark:bg-surface-700 dark:hover:bg-surface-600 dark:data-[p~=checked]:bg-primary-500 dark:data-[p~=checked]:hover:bg-primary-600",
    ),
  },

  button: {
    root: buttonRoot,
    icon: "h-4 w-4 shrink-0",
    loadingIcon: "h-4 w-4 shrink-0 animate-spin",
    label: "min-w-0 truncate",
  },

  badge: {
    root: tagRoot,
  },

  tag: {
    root: tagRoot,
    icon: "h-3.5 w-3.5",
    label: "truncate",
  },

  message: {
    root: messageRoot,
    contentWrapper: "flex min-w-0 flex-1 items-start gap-2",
    content: "flex min-w-0 flex-1 items-start gap-2",
    icon: "mt-0.5 h-4 w-4 shrink-0",
    text: "min-w-0 flex-1",
    closeButton:
      "ml-auto inline-flex h-7 w-7 shrink-0 items-center justify-center rounded text-current/60 transition-colors hover:bg-black/5 hover:text-current focus-visible:ring-2 focus-visible:ring-current/30 focus-visible:outline-none dark:hover:bg-white/10",
    closeIcon: "h-4 w-4",
  },

  toast: {
    root: "fixed z-[100] flex w-80 max-w-[calc(100vw-2rem)] flex-col gap-2",
    message: "",
  },

  menu: {
    root: overlay,
    list: "flex min-w-40 flex-col gap-0.5",
    itemContent:
      "flex cursor-pointer items-center gap-2 rounded-md px-2.5 py-1.5 text-sm text-surface-700 transition-colors hover:bg-surface-100 dark:text-surface-200 dark:hover:bg-surface-800",
    itemLink: "flex min-w-0 flex-1 items-center gap-2",
    itemIcon: "h-3.5 w-3.5 shrink-0 text-muted-color",
    itemLabel: "min-w-0 flex-1 truncate",
    submenuLabel:
      "px-2.5 pt-2 pb-1 text-[11px] font-semibold tracking-wide text-surface-400 uppercase first:pt-1 dark:text-surface-500",
    separator: "my-1 border-t border-surface-200 dark:border-surface-800",
  },

  contextmenu: {
    root: cn(overlay, "z-[1100] mt-0 min-w-44"),
    rootList: "flex flex-col gap-0.5 outline-none",
    item: menuItem,
    itemContent:
      "flex cursor-pointer items-center gap-2 rounded-md px-2.5 py-1.5 text-sm text-surface-700 transition-colors hover:bg-surface-100 dark:text-surface-200 dark:hover:bg-surface-800",
    itemLink: "flex min-w-0 flex-1 items-center gap-2",
    itemIcon: "h-3.5 w-3.5 shrink-0 text-muted-color",
    itemLabel: "min-w-0 flex-1 truncate",
    submenu: cn(overlay, "absolute z-[1101] mt-0 min-w-44"),
    separator: "my-1 border-t border-surface-200 dark:border-surface-800",
  },

  tieredmenu: {
    root: cn(overlay, "z-[1100] min-w-44"),
    rootList: "flex flex-col gap-0.5 outline-none",
    item: menuItem,
    itemContent:
      "flex cursor-pointer items-center gap-2 rounded-md px-2.5 py-1.5 text-sm text-surface-700 transition-colors hover:bg-surface-100 dark:text-surface-200 dark:hover:bg-surface-800",
    itemLink: "flex min-w-0 flex-1 items-center gap-2",
    itemLabel: "min-w-0 flex-1 truncate",
    submenu: cn(overlay, "absolute left-full top-0 z-[1101] mt-0 min-w-44"),
    separator: "my-1 border-t border-surface-200 dark:border-surface-800",
    transition: overlayTransition,
  },

  selectbutton: {
    // overflow-hidden clips a checked option's background to the rounded border so
    // it can't bleed past the control's edge.
    root: "inline-flex gap-0.5 overflow-hidden rounded-md border border-surface-300 bg-surface-0 p-0.5 dark:border-surface-700 dark:bg-surface-950",
    pcToggleButton: {
      root: segmentOption,
      content: "inline-flex items-center justify-center",
      label: "sr-only",
    },
  },

  dialog: {
    mask: cn(dialogMask, "z-50"),
    root: dialogRoot(),
    header: dialogHeader,
    title: dialogTitle,
    content: dialogContent,
    footer: dialogFooter,
    pcMaximizeButton: {
      root: "rounded-md p-1 text-muted-color transition-colors hover:bg-surface-100 hover:text-surface-600 dark:hover:bg-surface-800 dark:hover:text-surface-200",
    },
    pcCloseButton: {
      root: "rounded-md p-1 text-muted-color transition-colors hover:bg-surface-100 hover:text-surface-600 dark:hover:bg-surface-800 dark:hover:text-surface-200",
    },
    transition: dialogTransition,
  },

  drawer: {
    mask: "pointer-events-auto fixed inset-0 z-50 bg-surface-950/30",
    root: drawerRoot(),
    header:
      "flex shrink-0 items-center justify-between border-b border-surface-200 px-4 py-3 dark:border-surface-800",
    title: "min-w-0 flex-1 truncate text-sm font-semibold",
    content: "min-h-0 flex-1 overflow-auto",
    pcCloseButton: {
      root: cn(buttonBase, "h-8 w-8 rounded-full", buttonText.secondary),
      icon: "h-4 w-4",
    },
    transition: {
      enterFromClass: "translate-x-full",
      enterActiveClass:
        "transition-transform duration-200 ease-[cubic-bezier(0.16,1,0.3,1)]",
      enterToClass: "translate-x-0",
      leaveFromClass: "translate-x-0",
      leaveActiveClass: "transition-transform duration-150 ease-in",
      leaveToClass: "translate-x-full",
      onBeforeEnter: rememberDrawerOpener,
      onAfterLeave: returnDrawerFocus,
    },
  },

  confirmdialog: {
    mask: cn(dialogMask, "z-[60]"),
    root: dialogRoot("max-w-md"),
    header: dialogHeader,
    title: dialogTitle,
    content: "min-h-0 overflow-auto px-5 py-5",
    footer: dialogFooter,
    transition: dialogTransition,
  },

  popover: {
    root: "z-50 mt-1.5 rounded-lg border border-surface-200 bg-surface-0 shadow-lg ring-1 ring-surface-950/5 dark:border-surface-700 dark:bg-surface-900 dark:ring-surface-0/5",
    // Taller content scrolls inside: the page scrolling or the window
    // resizing would close the popover.
    content: "max-h-[calc(100dvh-6rem)] overflow-y-auto overscroll-contain p-3",
    transition: { ...overlayTransition, onAfterEnter: focusIntoPopover },
  },

  card: {
    root: "overflow-hidden rounded-lg border border-surface-200 bg-surface-0 text-surface-800 shadow-sm ring-1 ring-surface-950/[0.02] dark:border-surface-800 dark:bg-surface-950 dark:text-surface-100 dark:ring-surface-0/[0.03]",
    header: "border-b border-surface-200 dark:border-surface-800",
    body: "p-4",
    caption: "mb-3",
    title: "text-base font-semibold text-surface-900 dark:text-surface-0",
    subtitle: "mt-1 text-sm text-muted-color",
    content: "text-sm",
    footer: "mt-4 flex items-center justify-end gap-2",
  },

  panel: {
    root: "rounded-lg border border-surface-200 bg-surface-0 text-surface-800 dark:border-surface-800 dark:bg-surface-950 dark:text-surface-100",
    header:
      "flex items-center justify-between gap-3 border-b border-surface-200 px-4 py-3 dark:border-surface-800",
    title: "min-w-0 flex-1 truncate text-sm font-semibold",
    headerActions: "flex shrink-0 items-center gap-1",
    pcToggleButton: {
      root: cn(buttonBase, "h-8 w-8 rounded-md", buttonText.secondary),
      icon: "h-4 w-4",
    },
    contentContainer: "overflow-hidden",
    contentWrapper: "p-4",
    content: "text-sm",
    footer: "border-t border-surface-200 px-4 py-3 dark:border-surface-800",
    transition: overlayTransition,
  },

  fieldset: {
    root: "flex min-w-0 flex-col",
    legend:
      "mb-1 text-xs font-semibold tracking-wide text-surface-500 uppercase dark:text-surface-400",
    toggleButton:
      "-mx-1 inline-flex cursor-pointer items-center gap-1.5 rounded-md px-1 py-0.5 uppercase hover:text-surface-800 focus-visible:ring-2 focus-visible:ring-primary-500/40 focus-visible:outline-none dark:hover:text-surface-100",
    toggleIcon: "h-3 w-3",
    contentContainer: "min-w-0",
    content: "flex min-w-0 flex-col gap-4 pt-3",
    // Folding hides the fields at once: a fade-out would leave them
    // focusable while Tab moves on.
    transition: { css: false },
  },

  toolbar: {
    root: "flex flex-wrap items-center justify-between gap-3 rounded-md border border-surface-200 bg-surface-0 px-3 py-2 dark:border-surface-800 dark:bg-surface-950",
    start: "flex min-w-0 items-center gap-2",
    center: "flex min-w-0 items-center gap-2",
    end: "flex min-w-0 items-center justify-end gap-2",
  },

  divider: {
    root: "my-3 flex items-center border-0 text-xs font-medium text-muted-color before:h-px before:flex-1 before:bg-surface-200 after:h-px after:flex-1 after:bg-surface-200 dark:before:bg-surface-800 dark:after:bg-surface-800",
    content:
      "mx-3 inline-flex shrink-0 items-center gap-1 bg-surface-0 px-1 dark:bg-surface-950",
  },

  knob: {
    root: "inline-flex",
    range: "fill-none",
    value: "fill-none",
    text: "text-[1.3rem] font-semibold",
  },

  skeleton: {
    root: "animate-pulse rounded-md bg-surface-100 dark:bg-surface-800",
  },

  progressspinner: {
    root: "h-8 w-8 text-primary-500",
    spin: "h-full w-full motion-safe:animate-spin [animation-duration:.8s]",
    circle: "fill-transparent stroke-current [stroke-width:3]",
  },

  datepicker: {
    root: "relative block w-full",
    pcInputText: { root: inputBase },
    dropdown:
      "absolute right-0 top-0 flex h-full items-center px-2 text-muted-color transition-colors hover:text-surface-700 dark:hover:text-surface-200",
    dropdownIcon: "h-4 w-4",
    inputIconContainer:
      "absolute right-3 top-1/2 -translate-y-1/2 text-muted-color",
    inputIcon: "h-4 w-4",
    clearIcon:
      "absolute right-3 top-1/2 h-4 w-4 -translate-y-1/2 cursor-pointer text-muted-color hover:text-surface-700 dark:hover:text-surface-200",
    panel: overlay,
    transition: overlayTransition,
    calendarContainer: "p-2",
    calendar: "min-w-64",
    header:
      "flex items-center justify-between gap-2 border-b border-surface-200 px-2 py-2 dark:border-surface-800",
    title: "flex items-center gap-1 text-sm font-medium",
    pcPrevButton: {
      root: cn(buttonBase, "h-8 w-8 rounded-md", buttonText.secondary),
      icon: "h-4 w-4",
    },
    pcNextButton: {
      root: cn(buttonBase, "h-8 w-8 rounded-md", buttonText.secondary),
      icon: "h-4 w-4",
    },
    selectMonth:
      "rounded px-2 py-1 text-sm transition-colors hover:bg-surface-100 dark:hover:bg-surface-800",
    selectYear:
      "rounded px-2 py-1 text-sm transition-colors hover:bg-surface-100 dark:hover:bg-surface-800",
    dayView: "w-full border-collapse",
    weekDay: "text-xs font-medium text-muted-color",
    dayCell: "p-0.5 text-center",
    day: "mx-auto flex h-8 w-8 items-center justify-center rounded-md text-sm transition-colors hover:bg-surface-100 data-[p-selected=true]:bg-primary-500 data-[p-selected=true]:text-white data-[p-today=true]:font-semibold dark:hover:bg-surface-800",
    monthView: "grid grid-cols-3 gap-1 p-2",
    month:
      "rounded-md px-3 py-2 text-center text-sm transition-colors hover:bg-surface-100 data-[p-selected=true]:bg-primary-500 data-[p-selected=true]:text-white dark:hover:bg-surface-800",
    yearView: "grid grid-cols-3 gap-1 p-2",
    year: "rounded-md px-3 py-2 text-center text-sm transition-colors hover:bg-surface-100 data-[p-selected=true]:bg-primary-500 data-[p-selected=true]:text-white dark:hover:bg-surface-800",
    timePicker:
      "flex items-center justify-center gap-2 border-t border-surface-200 p-2 dark:border-surface-800",
    hourPicker: "flex flex-col items-center gap-1",
    minutePicker: "flex flex-col items-center gap-1",
    secondPicker: "flex flex-col items-center gap-1",
    ampmPicker: "flex flex-col items-center gap-1",
    separator: "text-sm",
    buttonbar:
      "flex items-center justify-between border-t border-surface-200 p-2 dark:border-surface-800",
    pcIncrementButton: {
      root: cn(buttonBase, "h-7 w-7 rounded-md", buttonText.secondary),
      icon: "h-3.5 w-3.5",
    },
    pcDecrementButton: {
      root: cn(buttonBase, "h-7 w-7 rounded-md", buttonText.secondary),
      icon: "h-3.5 w-3.5",
    },
    pcTodayButton: {
      root: cn(buttonBase, buttonSize.small, buttonText.primary),
    },
    pcClearButton: {
      root: cn(buttonBase, buttonSize.small, buttonText.secondary),
    },
  },

  tabs: { root: "flex min-h-0 min-w-0 flex-col" },
  tablist: {
    root: "sticky top-0 z-20 min-w-0 shrink-0 overflow-hidden border-b border-surface-200 bg-surface-0/95 backdrop-blur dark:border-surface-800 dark:bg-surface-950/95",
    content:
      "min-w-0 overflow-x-auto overflow-y-hidden scroll-smooth [scrollbar-width:none] [&::-webkit-scrollbar]:hidden",
    tabList:
      "flex w-max min-w-full flex-nowrap gap-1 py-0 pl-1 after:block after:w-8 after:shrink-0 after:content-['']",
    activeBar: "hidden",
    prevButton:
      "absolute inset-y-0 left-0 z-30 flex w-8 cursor-pointer items-center justify-center bg-linear-to-r from-surface-0 via-surface-0 to-transparent text-surface-500 outline-none transition-colors hover:text-surface-900 focus-visible:ring-2 focus-visible:ring-primary-500/35 dark:from-surface-950 dark:via-surface-950 dark:text-surface-400 dark:hover:text-surface-0 [&>svg]:h-4 [&>svg]:w-4",
    nextButton:
      "absolute inset-y-0 right-0 z-30 flex w-8 cursor-pointer items-center justify-center bg-linear-to-l from-surface-0 via-surface-0 to-transparent text-surface-500 outline-none transition-colors hover:text-surface-900 focus-visible:ring-2 focus-visible:ring-primary-500/35 dark:from-surface-950 dark:via-surface-950 dark:text-surface-400 dark:hover:text-surface-0 [&>svg]:h-4 [&>svg]:w-4",
  },
  tab: {
    root: "-mb-px flex shrink-0 cursor-pointer items-center gap-1.5 whitespace-nowrap border-b-2 border-transparent px-3 py-2 text-sm font-medium text-surface-500 transition-colors dark:text-surface-400 hover:text-surface-800 data-[p-active=true]:border-primary-500 data-[p-active=true]:text-surface-900 dark:hover:text-surface-200 dark:data-[p-active=true]:text-surface-0",
  },
  // The inner band leaves room for a panel's focus outline inside the scroll
  // box, clear of the panel's text; the negative margin keeps the text in line
  // with the tab strip.
  tabpanels: {
    root: "-mx-1.5 min-h-0 flex-1 overflow-auto px-1.5 pt-4 pb-1.5",
  },
  tabpanel: {
    root: {
      class: "h-full",
      onFocus: onTabPanelFocus,
    },
  },

  datatable: {
    root: gridClasses.root,
    mask: gridClasses.mask,
    loadingIcon: "h-5 w-5 animate-spin text-primary-500",
    pcPaginator: paginator,
    tableContainer: gridClasses.tableContainer,
    table: gridClasses.table,
    thead: gridClasses.thead,
    column: {
      headerCell: gridClasses.headerCell,
      bodyCell: gridClasses.bodyCell,
      columnHeaderContent: gridClasses.columnHeaderContent,
      sortIcon: gridClasses.sortIcon,
    },
    bodyRow: gridClasses.bodyRow,
    emptyMessageCell: gridClasses.emptyMessageCell,
    pcRowCheckbox: checkbox,
    pcHeaderCheckbox: checkbox,
  },

  paginator,
};
