import {
  onActivated,
  onBeforeUnmount,
  onDeactivated,
  onMounted,
  toValue,
  type MaybeRefOrGetter,
} from "vue";

export const PanelCommand = {
  // Edit the location the panel shows (a path, a key prefix), like Ctrl+L in
  // a browser.
  Location: "location",
} as const;
export type PanelCommand = (typeof PanelCommand)[keyof typeof PanelCommand];

interface Registration {
  el: MaybeRefOrGetter<HTMLElement | null | undefined>;
  command: PanelCommand;
  run: () => void;
  focusedAt: number;
}

const registrations = new Set<Registration>();
let clock = 0;

// Lets a panel answer a command while focus sits on the tab that shows it
// rather than inside the panel. The tab names the region it controls with
// aria-controls; the command runs in the panel in that region that held
// focus last, or the first one if none did.
export function usePanelCommand(
  el: MaybeRefOrGetter<HTMLElement | null | undefined>,
  command: PanelCommand,
  run: () => void,
): { focused: () => void } {
  const reg: Registration = { el, command, run, focusedAt: 0 };
  const add = () => registrations.add(reg);
  const drop = () => registrations.delete(reg);
  onMounted(add);
  onActivated(add);
  onDeactivated(drop);
  onBeforeUnmount(drop);
  return { focused: () => (reg.focusedAt = ++clock) };
}

// A tab that is focused but not selected does not show its region, so a
// command from it has no panel to run in.
function controlledRegion(from: EventTarget | null): HTMLElement | null {
  if (!(from instanceof Element)) return null;
  const control = from.closest("[aria-controls]");
  if (!control || control.getAttribute("aria-selected") === "false")
    return null;
  const id = control.getAttribute("aria-controls");
  return id ? document.getElementById(id) : null;
}

// Runs the command for the panel the focused tab controls; false when that
// tab controls no panel that answers it.
export function runPanelCommand(
  command: PanelCommand,
  from: EventTarget | null,
): boolean {
  const region = controlledRegion(from);
  if (!region) return false;
  let best: Registration | undefined;
  for (const reg of registrations) {
    const el = toValue(reg.el);
    if (reg.command !== command || !el || !region.contains(el)) continue;
    if (!best || reg.focusedAt > best.focusedAt) best = reg;
  }
  best?.run();
  return Boolean(best);
}
