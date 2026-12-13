// Whether the user is dragging a layout divider right now. Widgets refit as it
// moves but hold expensive side effects (a remote PTY resize, a server
// round-trip) until the drag ends.
//
// The drag ends on pointerup. A lost pointerup shows up as the next pointer
// event with no button pressed, or as the window losing focus; with no button
// known to be held (a keyboard or touch resize), a drag idle for IDLE_END_MS
// ends by itself. A pointer held still keeps the drag going.
export const IDLE_END_MS = 250;

const endListeners = new Set<() => void>();
const endEvents = ["pointerup", "pointercancel", "mouseup", "touchend", "blur"];
let active = false;
let held = false;
let idle: ReturnType<typeof setTimeout> | undefined;

if (typeof window !== "undefined") {
  window.addEventListener("pointerdown", () => (held = true), true);
  window.addEventListener("pointerup", () => (held = false), true);
  window.addEventListener("pointercancel", () => (held = false), true);
  window.addEventListener("blur", () => (held = false));
  window.addEventListener(
    "pointermove",
    (event) => {
      if (event.buttons !== 0) return;
      held = false;
      if (active) endLayoutDrag();
    },
    true,
  );
}

export function isLayoutDragging(): boolean {
  return active;
}

function idleCheck(): void {
  if (held) idle = setTimeout(idleCheck, IDLE_END_MS);
  else endLayoutDrag();
}

// Starts a drag, or keeps the current one alive; call it on every move.
export function touchLayoutDrag(): void {
  clearTimeout(idle);
  idle = setTimeout(idleCheck, IDLE_END_MS);
  if (active) return;
  active = true;
  for (const type of endEvents)
    window.addEventListener(type, endLayoutDrag, true);
}

export function endLayoutDrag(): void {
  clearTimeout(idle);
  idle = undefined;
  if (!active) return;
  active = false;
  for (const type of endEvents)
    window.removeEventListener(type, endLayoutDrag, true);
  for (const listener of [...endListeners]) listener();
}

// Returns a function that removes the listener.
export function onLayoutDragEnd(listener: () => void): () => void {
  endListeners.add(listener);
  return () => endListeners.delete(listener);
}
