// PrimeVue's popup Menu focuses its list with no item active and offers no
// prop or pass-through to change that; its list keydown handler moves to the
// first item on ArrowDown, so a menu opened from the keyboard sends one.
// menuFirstItem.test.ts pins that behaviour against the real component.
export function focusFirstMenuItem(list: EventTarget | null): void {
  list?.dispatchEvent(
    new KeyboardEvent("keydown", { key: "ArrowDown", code: "ArrowDown" }),
  );
}
