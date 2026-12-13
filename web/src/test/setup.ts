import { config, enableAutoUnmount } from "@vue/test-utils";
import { afterAll, afterEach, vi } from "vitest";
import PrimeVue from "primevue/config";
import ToastService from "primevue/toastservice";
import ConfirmationService from "primevue/confirmationservice";
import { KeyboardTooltip } from "../primevue/keyboardTooltip";
import { primeVuePassthrough } from "../primevue/preset";

if (!globalThis.HTMLElement) {
  globalThis.HTMLElement = window.HTMLElement;
}

// jsdom implements neither ResizeObserver (PrimeVue Tabs' ink bar) nor matchMedia
// (Select); stub both so widgets mount under test.
if (!window.ResizeObserver) {
  window.ResizeObserver = class {
    observe() {}
    unobserve() {}
    disconnect() {}
  };
}

if (!window.matchMedia) {
  window.matchMedia = vi.fn().mockImplementation((query: string) => ({
    matches: false,
    media: query,
    onchange: null,
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
    addListener: vi.fn(),
    removeListener: vi.fn(),
    dispatchEvent: vi.fn(),
  }));
}

// jsdom's own frame loop can stop for the rest of a file once earlier tests
// have faked timers; frames on the global setTimeout follow fake timers too.
window.requestAnimationFrame = (cb) =>
  setTimeout(() => cb(performance.now()), 16) as unknown as number;
window.cancelAnimationFrame = (id) => clearTimeout(id);

// jsdom only treats pointers from real input as active, so capturing the
// synthetic pointers that tests dispatch would throw NotFoundError.
Element.prototype.setPointerCapture = () => {};
Element.prototype.releasePointerCapture = () => {};

Object.defineProperty(HTMLCanvasElement.prototype, "getContext", {
  configurable: true,
  value: () => ({
    setTransform() {},
    clearRect() {},
    fillRect() {},
    beginPath() {},
    rect() {},
    roundRect() {},
    moveTo() {},
    lineTo() {},
    closePath() {},
    arc() {},
    ellipse() {},
    fill() {},
    stroke() {},
    save() {},
    restore() {},
    translate() {},
    scale() {},
    rotate() {},
    fillText() {},
    strokeText() {},
    drawImage() {},
  }),
});

// Register the PrimeVue plugin (+ Toast/Confirmation services) for every mounted
// component so PrimeVue widgets and useToast/useConfirm resolve in unit tests.
config.global.plugins = [
  [PrimeVue, { unstyled: true, pt: primeVuePassthrough }],
  ToastService,
  ConfirmationService,
];

// Widgets start timers on mount that they never cancel (PrimeVue TabList's ink
// bar runs 150 ms later). One still pending when a file ends fires after jsdom
// is torn down and fails the run on a missing HTMLElement, so whatever is left
// once a file's tests are done is dropped.
const pendingTimers = new Set<ReturnType<typeof setTimeout>>();
const realSetTimeout = globalThis.setTimeout;
const realClearTimeout = globalThis.clearTimeout;
globalThis.setTimeout = ((
  handler: TimerHandler,
  delay?: number,
  ...args: unknown[]
) => {
  const id = realSetTimeout(
    (...callArgs: unknown[]) => {
      pendingTimers.delete(id);
      if (typeof handler === "function") handler(...callArgs);
    },
    delay,
    ...args,
  );
  pendingTimers.add(id);
  return id;
}) as typeof setTimeout;
globalThis.clearTimeout = ((id?: ReturnType<typeof setTimeout>) => {
  if (id !== undefined) pendingTimers.delete(id);
  realClearTimeout(id);
}) as typeof clearTimeout;
afterAll(() => {
  for (const id of pendingTimers) realClearTimeout(id);
  pendingTimers.clear();
});

config.global.directives = { tooltip: KeyboardTooltip };

// Render RouterLink as a plain anchor when no router is installed in a unit test.
config.global.stubs = {
  RouterLink: { props: ["to"], template: "<a><slot /></a>" },
};

// Every mounted wrapper is unmounted after its test, so a component left
// behind cannot keep reacting to shared state (a useLocalStorage key, a
// document listener) while the next test runs. After-hooks run last-registered
// first: the unmount runs before the body is emptied, while each component's
// teleported DOM is still attached. A test file's own after-hooks run before
// both, so they must not empty the body themselves.
afterEach(() => {
  document.body.innerHTML = "";
});
enableAutoUnmount(afterEach);
