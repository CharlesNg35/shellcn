import {
  onActivated,
  onBeforeUnmount,
  onDeactivated,
  ref,
  shallowRef,
  watch,
  type Ref,
} from "vue";
import { tryOnScopeDispose, useResizeObserver } from "@vueuse/core";
import type { IDisposable, Terminal } from "@xterm/xterm";
import type { FitAddon } from "@xterm/addon-fit";
import type { TerminalOutput } from "./flowControl";
import { terminalLogger } from "./logger";
import type { TerminalDisplay } from "./preferences";
import { terminalFontFamily, terminalTheme } from "./themes";
import "./fonts/powerline.css";
import {
  acquireWebglContext,
  hasHardwareWebgl,
  releaseWebglContext,
} from "./webglBudget";
import { cancelLayout, requestLayout, type LayoutJob } from "@/lib/layoutBatch";
import { createResizeDebouncer } from "./resizeDebouncer";
import { isLayoutDragging, onLayoutDragEnd } from "@/lib/layoutDrag";

interface Size {
  cols: number;
  rows: number;
}

export interface XtermOptions {
  container: Ref<HTMLElement | null>;
  output: TerminalOutput;
  fontSize: Ref<number>;
  fontFamily?: Ref<string>;
  display: Ref<TerminalDisplay>;
  dark: Ref<boolean>;
  screenReaderMode: Ref<boolean>;
  onData: (data: string) => void;
  // Return false to keep a key event from the terminal (and the remote shell).
  onKey: (event: KeyboardEvent) => boolean;
  onResize: (cols: number, rows: number) => void;
  // The title the remote program sets (OSC 0/2), e.g. user@host:dir.
  onTitle?: (title: string) => void;
  // OSC handlers by number; return true when the sequence was handled.
  osc?: Record<number, (data: string) => boolean>;
}

// useXterm owns one xterm instance for a component: lazy engine load, a guard
// against unmounting mid-load, fit-to-container, theme/font/a11y options, and a
// WebGL renderer granted only while the terminal is active.
export function useXterm(options: XtermOptions) {
  const term = shallowRef<Terminal | null>(null);
  const loading = ref(true);
  const failed = ref(false);
  let fit: FitAddon | null = null;
  let webgl: IDisposable | null = null;
  let webglLoading = false;
  let alive = true;
  let active = true;
  const subscriptions: IDisposable[] = [];

  function measurable(): boolean {
    const el = options.container.value;
    return !!el && el.clientWidth > 0 && el.clientHeight > 0;
  }

  function measure(): Size | null {
    if (!fit || !term.value || !measurable()) return null;
    // Mid-drag the pane resizes but the terminal keeps its grid: refitting
    // means re-laying out every row and resizing the WebGL canvas, too slow to
    // do for many panes on every frame. It refits once the drag ends.
    if (isLayoutDragging()) return null;
    try {
      const size = fit.proposeDimensions();
      return size && size.cols > 0 && size.rows > 0 ? size : null;
    } catch {
      return null;
    }
  }

  const resizer = createResizeDebouncer(() => term.value);
  const fittable: LayoutJob<Size> = {
    measure,
    apply: (size) => resizer.resize(size.cols, size.rows),
  };

  function fitNow(): void {
    const size = measure();
    if (size) resizer.now(size.cols, size.rows);
  }
  // Resize observations arrive at most once a frame and batch with the other
  // panes; long scrollbacks defer their column reflow (see resizeDebouncer).
  useResizeObserver(options.container, () => requestLayout(fittable));
  tryOnScopeDispose(onLayoutDragEnd(() => requestLayout(fittable)));

  async function enableWebgl(): Promise<void> {
    if (!alive || !active || webgl || webglLoading || !term.value) return;
    if (!hasHardwareWebgl() || !acquireWebglContext()) return;
    webglLoading = true;
    try {
      const { WebglAddon } = await import("@xterm/addon-webgl");
      if (!alive || !active || !term.value) {
        releaseWebglContext();
        return;
      }
      const addon = new WebglAddon();
      addon.onContextLoss(() => disableWebgl());
      term.value.loadAddon(addon);
      webgl = addon;
      // The WebGL renderer snaps cells to whole device pixels, so the column
      // count the DOM renderer fitted no longer fills the pane.
      requestLayout(fittable);
    } catch {
      releaseWebglContext();
    } finally {
      webglLoading = false;
    }
  }

  function disableWebgl(): void {
    if (!webgl) return;
    const addon = webgl;
    webgl = null;
    const t = term.value;
    const blink = t?.options.cursorBlink;
    // addon-webgl 0.19 never disposes its cursor-blink timer, which then pins
    // the whole terminal; switching blink off first makes the renderer drop it.
    if (t && blink) t.options.cursorBlink = false;
    try {
      addon.dispose();
    } catch {
      /* already disposed by a context loss */
    }
    if (t && blink && alive) t.options.cursorBlink = blink;
    releaseWebglContext();
    if (alive && t) requestLayout(fittable);
  }

  async function mount(): Promise<void> {
    failed.value = false;
    loading.value = true;
    let created: Terminal | null = null;
    try {
      const [
        { Terminal },
        { FitAddon },
        { WebLinksAddon },
        { Unicode11Addon },
      ] = await Promise.all([
        import("@xterm/xterm"),
        import("@xterm/addon-fit"),
        import("@xterm/addon-web-links"),
        import("@xterm/addon-unicode11"),
        import("@xterm/xterm/css/xterm.css"),
      ]);
      const el = options.container.value;
      if (!alive || !el) return;
      const t = new Terminal({
        ...options.display.value,
        allowProposedApi: true,
        fontFamily: terminalFontFamily(options.fontFamily?.value),
        fontSize: options.fontSize.value,
        logger: terminalLogger,
        screenReaderMode: options.screenReaderMode.value,
        theme: terminalTheme(options.dark.value),
      });
      created = t;
      const fitAddon = new FitAddon();
      t.loadAddon(fitAddon);
      t.loadAddon(new WebLinksAddon());
      // Shells, vim and tmux count emoji and CJK as two cells; xterm's default
      // widths predate that and would misplace the cursor after them.
      t.loadAddon(new Unicode11Addon());
      t.unicode.activeVersion = "11";
      t.attachCustomKeyEventHandler(options.onKey);
      subscriptions.push(
        t.onData(options.onData),
        t.onResize(({ cols, rows }) => options.onResize(cols, rows)),
        t.onTitleChange((title) => options.onTitle?.(title)),
        ...Object.entries(options.osc ?? {}).map(([code, handler]) =>
          t.parser.registerOscHandler(Number(code), handler),
        ),
      );
      t.open(el);
      term.value = t;
      fit = fitAddon;
      fitNow();
      options.output.attach(t);
      void enableWebgl();
    } catch {
      teardown();
      // term is only set once open succeeds, so teardown cannot see this one.
      if (created && created !== term.value) {
        try {
          created.dispose();
        } catch {
          /* half-initialised; nothing more to release */
        }
      }
      failed.value = true;
    } finally {
      loading.value = false;
    }
  }

  function teardown(): void {
    cancelLayout(fittable);
    resizer.cancel();
    for (const sub of subscriptions.splice(0)) sub.dispose();
    disableWebgl();
    try {
      term.value?.dispose();
    } catch {
      /* already disposed */
    }
    term.value = null;
    fit = null;
  }

  watch(options.fontSize, (size) => {
    if (!term.value) return;
    term.value.options.fontSize = size;
    fitNow();
  });
  watch(
    () => options.fontFamily?.value,
    (family) => {
      if (!term.value) return;
      term.value.options.fontFamily = terminalFontFamily(family);
      fitNow();
    },
  );
  watch(options.display, (display) => {
    if (term.value) Object.assign(term.value.options, display);
  });
  watch(options.dark, (dark) => {
    if (term.value) term.value.options.theme = terminalTheme(dark);
  });
  watch(options.screenReaderMode, (enabled) => {
    if (term.value) term.value.options.screenReaderMode = enabled;
  });

  onActivated(() => {
    active = true;
    void enableWebgl();
    fitNow();
  });
  onDeactivated(() => {
    active = false;
    disableWebgl();
  });
  onBeforeUnmount(() => {
    alive = false;
    teardown();
  });

  return { term, loading, failed, mount, fit: fitNow };
}
