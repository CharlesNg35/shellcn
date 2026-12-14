/* eslint-disable vue/one-component-per-file */
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { defineComponent, h, KeepAlive, nextTick, ref } from "vue";
import { mount, flushPromises } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { seedConnection } from "@/test/seedConnection";
import PrimeVue from "primevue/config";
import Dialog from "primevue/dialog";
import ConfirmDialog from "primevue/confirmdialog";
import { installFetch } from "@/test/fetchMock";
import { useConnectionStatusStore } from "@/stores/connectionStatus";
import { ConnectionSessionState } from "@/api/connectionSession";
import { primeVuePassthrough } from "@/primevue/preset";
import { cleanupConnection } from "@/stores/connectionCleanup";
import { useStreamChannelsStore } from "@/stores/streamChannels";
import { useLiveBudgetStore } from "@/stores/liveBudget";
import { useStream } from "@/composables/useStream";
import { useTerminalWorkspaceStore } from "./terminal/workspaceStore";
import { useTerminalPreferences } from "./terminal/preferences";
import { SHELL_INTEGRATION } from "./terminal/osc7";
import { folderKey, useShellFolderStore } from "@/stores/shellFolders";

const mockSearch = vi.hoisted(() => ({
  instances: [] as Array<{
    findNext: ReturnType<typeof vi.fn>;
    findPrevious: ReturnType<typeof vi.fn>;
    clearDecorations: ReturnType<typeof vi.fn>;
    onDidChangeResults: ReturnType<typeof vi.fn>;
  }>,
}));
const mockTerminal = vi.hoisted(() => ({
  options: [] as Array<Record<string, unknown>>,
  keyHandlers: [] as Array<(e: KeyboardEvent) => boolean>,
  dataHandlers: [] as Array<(data: string) => void>,
  oscHandlers: [] as Array<{ ident: number; fn: (data: string) => boolean }>,
  writes: [] as string[],
  failOpen: false,
  disposed: 0,
  clearedSelections: 0,
  selection: "",
  rows: [] as string[],
  selectionHandlers: [] as Array<() => void>,
  instances: [] as Array<{
    unicode: { activeVersion: string };
    modes: { bracketedPasteMode: boolean };
    addons: unknown[];
    userTypes(data: string): void;
    answers(data: string): void;
    refitsTo(cols: number, rows: number): void;
  }>,
}));

vi.mock("@xterm/xterm", () => ({
  Terminal: class {
    cols = 80;
    rows = 24;
    options = {};
    textarea: HTMLTextAreaElement | undefined;
    unicode = { activeVersion: "6" };
    modes = { bracketedPasteMode: false };
    buffer = {
      normal: { length: 0 },
      active: {
        get length() {
          return mockTerminal.rows.length;
        },
        getLine: (i: number) =>
          i < mockTerminal.rows.length
            ? {
                isWrapped: false,
                translateToString: () => mockTerminal.rows[i],
              }
            : undefined,
      },
    };
    addons: unknown[] = [];
    constructor(options: Record<string, unknown>) {
      this.options = options;
      mockTerminal.options.push(options);
      mockTerminal.instances.push(this);
    }
    dataFns: Array<(data: string) => void> = [];
    keyFns: Array<(event: { key: string }) => void> = [];
    open(parent: HTMLElement) {
      if (mockTerminal.failOpen) {
        mockTerminal.failOpen = false;
        throw new Error("no rendering context");
      }
      const screen = document.createElement("div");
      screen.className = "xterm-screen";
      parent.appendChild(screen);
      const scrollbar = document.createElement("div");
      scrollbar.className = "scrollbar";
      parent.appendChild(scrollbar);
      this.textarea = document.createElement("textarea");
      parent.appendChild(this.textarea);
    }
    // A keystroke: xterm announces the key, then sends it.
    userTypes(data: string) {
      for (const fn of this.keyFns) fn({ key: data });
      for (const fn of this.dataFns) fn(data);
    }
    // A report the terminal sends by itself, such as a DA1 reply.
    answers(data: string) {
      for (const fn of this.dataFns) fn(data);
    }
    paste(text: string) {
      const lines = text.replace(/\r?\n/g, "\r");
      const data = this.modes.bracketedPasteMode
        ? `\x1b[200~${lines}\x1b[201~`
        : lines;
      for (const fn of this.dataFns) fn(data);
    }
    onKey(fn: (event: { key: string }) => void) {
      this.keyFns.push(fn);
      return { dispose() {} };
    }
    onWriteParsed() {
      return { dispose() {} };
    }
    write(data: string, cb?: () => void) {
      mockTerminal.writes.push(data);
      cb?.();
    }
    onData(fn: (data: string) => void) {
      mockTerminal.dataHandlers.push(fn);
      this.dataFns.push(fn);
      return { dispose() {} };
    }
    resizeFns: Array<(size: { cols: number; rows: number }) => void> = [];
    onResize(fn: (size: { cols: number; rows: number }) => void) {
      this.resizeFns.push(fn);
      return { dispose() {} };
    }
    // What a fit that changed the terminal's size reports.
    refitsTo(cols: number, rows: number) {
      this.cols = cols;
      this.rows = rows;
      for (const fn of this.resizeFns) fn({ cols, rows });
    }
    onTitleChange() {
      return { dispose() {} };
    }
    parser = {
      registerOscHandler(ident: number, fn: (data: string) => boolean) {
        mockTerminal.oscHandlers.push({ ident, fn });
        return { dispose() {} };
      },
    };
    input(data: string) {
      for (const fn of this.dataFns) fn(data);
    }
    onSelectionChange(fn: () => void) {
      mockTerminal.selectionHandlers.push(fn);
      return { dispose() {} };
    }
    getSelection() {
      return mockTerminal.selection;
    }
    hasSelection() {
      return mockTerminal.selection !== "";
    }
    loadAddon(addon: { activate?: (terminal: unknown) => void }) {
      addon.activate?.(this);
      this.addons.push(addon);
    }
    focus() {}
    clear() {}
    clearSelection() {
      mockTerminal.clearedSelections += 1;
    }
    reset() {}
    dispose() {
      mockTerminal.disposed += 1;
    }
    attachCustomKeyEventHandler(fn: (e: KeyboardEvent) => boolean) {
      mockTerminal.keyHandlers.push(fn);
    }
  },
}));
vi.mock("@xterm/xterm/css/xterm.css", () => ({}));
vi.mock("@xterm/addon-fit", () => ({
  FitAddon: class {
    fit() {}
    proposeDimensions() {
      return undefined;
    }
  },
}));
vi.mock("@xterm/addon-search", () => ({
  SearchAddon: class {
    findNext = vi.fn();
    findPrevious = vi.fn();
    clearDecorations = vi.fn();
    onDidChangeResults = vi.fn(() => ({ dispose() {} }));

    constructor() {
      mockSearch.instances.push(this);
    }
  },
}));
vi.mock("@xterm/addon-web-links", () => ({ WebLinksAddon: class {} }));
vi.mock("@xterm/addon-unicode11", () => ({ Unicode11Addon: class {} }));
const mockWebgl = vi.hoisted(() => ({
  blinkAtDispose: [] as unknown[],
}));
vi.mock("@xterm/addon-webgl", () => ({
  WebglAddon: class {
    owner: { options: Record<string, unknown> } | null = null;
    activate(terminal: { options: Record<string, unknown> }) {
      this.owner = terminal;
    }
    onContextLoss() {}
    dispose() {
      mockWebgl.blinkAtDispose.push(this.owner?.options.cursorBlink);
    }
  },
}));
const mockCodeMirror = vi.hoisted(() => ({
  value: "",
  onChange: null as ((value: string) => void) | null,
  diffOptions: null as unknown,
  createdValues: [] as string[],
  completionSets: [] as Array<{ labels: string[]; language?: string }>,
  languageSets: [] as string[],
  marks: [] as unknown[],
  selection: { from: 0, to: 0 },
  echoSetValue: false,
}));
const mockNoVnc = vi.hoisted(() => ({
  instances: [] as Array<{ disconnectCalls: number }>,
}));
vi.mock("../../codemirror", () => ({
  createCodeMirrorEditor: (
    _parent: HTMLElement,
    options: {
      value?: string;
      onChange?: (value: string) => void;
      onDocChanged?: () => void;
    },
  ) => {
    mockCodeMirror.createdValues.push(options.value ?? "");
    mockCodeMirror.onChange = (value: string) => {
      options.onChange?.(value);
      options.onDocChanged?.();
    };
    return { view: { destroy() {}, requestMeasure() {} } };
  },
  createCodeMirrorDiffView: (_parent: HTMLElement, options: unknown) => {
    mockCodeMirror.diffOptions = options;
    return { destroy() {}, syncTheme() {} };
  },
  editorValue: () => mockCodeMirror.value,
  setEditorValue: (_editor: unknown, value: string) => {
    if (mockCodeMirror.echoSetValue) mockCodeMirror.onChange?.(value);
  },
  setEditorCompletions: (
    _editor: unknown,
    catalog: { items: Array<{ label: string }> },
    language?: string,
  ) => {
    mockCodeMirror.completionSets.push({
      labels: catalog.items.map((item) => item.label),
      language,
    });
  },
  setEditorLanguage: (_editor: unknown, language: string) => {
    mockCodeMirror.languageSets.push(language);
  },
  setEditorReadOnly: () => {},
  syncCodeMirrorTheme: () => {},
  setEditorMarks: (_editor: unknown, marks: unknown[]) => {
    mockCodeMirror.marks = marks;
  },
  editorSelection: () => mockCodeMirror.selection,
  focusEditorAt: () => {},
  openEditorSearch: () => {},
}));
vi.mock("@novnc/novnc", () => ({
  default: class {
    disconnectCalls = 0;
    scaleViewport = false;
    clipViewport = false;
    resizeSession = false;
    background = "";
    constructor() {
      mockNoVnc.instances.push(this);
    }
    addEventListener() {}
    disconnect() {
      this.disconnectCalls += 1;
    }
  },
}));

class FakeResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}
vi.stubGlobal("ResizeObserver", FakeResizeObserver);

class FakePath2D {
  constructor(path?: string) {
    if (path === "bad path") throw new Error("invalid path");
  }
  rect() {}
  roundRect() {}
  moveTo() {}
  lineTo() {}
  quadraticCurveTo() {}
  arc() {}
  closePath() {}
}

class FakeWS {
  static instances: FakeWS[] = [];
  readyState = 0;
  closed = false;
  sent: string[] = [];
  readonly url: string;
  private handlers: Record<string, ((ev: unknown) => void)[]> = {};
  constructor(url: string) {
    this.url = url;
    FakeWS.instances.push(this);
  }
  send(data: string) {
    this.sent.push(data);
  }
  close() {
    this.readyState = 3;
    this.closed = true;
  }
  addEventListener(type: string, fn: (ev: unknown) => void) {
    (this.handlers[type] ??= []).push(fn);
  }
  emit(type: string, ev?: unknown) {
    if (type === "open") this.readyState = 1;
    if (type === "error") this.readyState = 3;
    if (type === "close") this.readyState = 3;
    for (const fn of this.handlers[type] ?? []) fn(ev);
  }
}

import TerminalPanel from "./TerminalPanel.vue";
import TerminalPane from "./terminal/TerminalPane.vue";
import LogStreamPanel from "./LogStreamPanel.vue";
import MetricsPanel from "./MetricsPanel.vue";
import CodeEditorPanel from "./CodeEditorPanel.vue";
import { STREAM_CHANNEL_RELEASE_GRACE_MS } from "@/stores/sessionLimits";
import { closeScopeKey } from "../core/closeGuard";
import { closeScope, useCloseGuardsStore } from "@/stores/closeGuards";

const scopeC1 = closeScope("dock", "c1", "q");
import QueryEditorPanel from "./QueryEditorPanel.vue";
import RemoteDesktopPanel from "./RemoteDesktopPanel.vue";
import StreamStatusBar from "./StreamStatusBar.vue";
import CanvasPanel from "./CanvasPanel.vue";

// Canvas frames draw on the next animation frame.
function canvasDrawn(): Promise<void> {
  return new Promise((resolve) => requestAnimationFrame(() => resolve()));
}
import TaskProgressPanel from "./TaskProgressPanel.vue";
import { IDLE_END_MS, touchLayoutDrag } from "@/lib/layoutDrag";
import { forgetCatalogs } from "../query/completionCache";
import QueryToolbar from "../query/QueryToolbar.vue";

const props = {
  connectionId: "c1",
  source: { routeId: "docker.container.exec", method: "WS" as const },
};

function streamSockets(): FakeWS[] {
  return FakeWS.instances.filter((ws) =>
    ws.url.includes("/api/connections/c1/x/docker.container.exec"),
  );
}

let pinia: ReturnType<typeof createPinia>;
let canvasOps: string[];

beforeEach(() => {
  pinia = createPinia();
  setActivePinia(pinia);
  seedConnection();
  useStreamChannelsStore().closeForConnection("c1");
  FakeWS.instances = [];
  forgetCatalogs();
  mockCodeMirror.value = "";
  mockCodeMirror.onChange = null;
  mockCodeMirror.diffOptions = null;
  mockCodeMirror.createdValues = [];
  mockCodeMirror.completionSets = [];
  mockCodeMirror.languageSets = [];
  canvasOps = [];
  const gradient = {
    addColorStop: (offset: number, color: string) =>
      canvasOps.push(`colorStop:${offset}:${color}`),
  };
  let textAlign: CanvasTextAlign = "start";
  const canvasContext = {
    setTransform: () => canvasOps.push("setTransform"),
    transform: () => canvasOps.push("transform"),
    clearRect: (x: number, y: number, width: number, height: number) =>
      canvasOps.push(`clearRect:${x}:${y}:${width}:${height}`),
    fillRect: () => canvasOps.push("fillRect"),
    beginPath: () => canvasOps.push("beginPath"),
    rect: (x: number) => {
      if (x === -1) throw new Error("bad rect");
      canvasOps.push("rect");
    },
    roundRect: () => canvasOps.push("roundRect"),
    moveTo: () => canvasOps.push("moveTo"),
    lineTo: () => canvasOps.push("lineTo"),
    arc: () => canvasOps.push("arc"),
    ellipse: () => canvasOps.push("ellipse"),
    quadraticCurveTo: () => canvasOps.push("quadraticCurveTo"),
    bezierCurveTo: () => canvasOps.push("bezierCurveTo"),
    closePath: () => canvasOps.push("closePath"),
    clip: () => canvasOps.push("clip"),
    fill: () => canvasOps.push("fill"),
    stroke: () => canvasOps.push("stroke"),
    save: () => canvasOps.push("save"),
    restore: () => canvasOps.push("restore"),
    fillText: (text: string, x: number, y: number) =>
      canvasOps.push(`fillText:${text}:${x}:${y}`),
    strokeText: (text: string, x: number, y: number) =>
      canvasOps.push(`strokeText:${text}:${x}:${y}`),
    drawImage: () => canvasOps.push("drawImage"),
    putImageData: () => canvasOps.push("putImageData"),
    setLineDash: (segments: number[]) =>
      canvasOps.push(`lineDash:${segments.join(",")}`),
    createLinearGradient: () => {
      canvasOps.push("linearGradient");
      return gradient;
    },
    createRadialGradient: () => {
      canvasOps.push("radialGradient");
      return gradient;
    },
    createConicGradient: () => {
      canvasOps.push("conicGradient");
      return gradient;
    },
    measureText: (text: string) => {
      canvasOps.push(`measureText:${text}`);
      return { width: text.length * 8 };
    },
    isPointInPath: () => true,
  };
  Object.defineProperty(canvasContext, "textAlign", {
    get: () => textAlign,
    set: (value: CanvasTextAlign) => {
      textAlign = value;
      canvasOps.push(`textAlign:${value}`);
    },
  });
  Object.defineProperty(canvasContext, "textBaseline", {
    set: (value) => canvasOps.push(`textBaseline:${value}`),
  });
  Object.defineProperty(canvasContext, "globalAlpha", {
    set: (value) => canvasOps.push(`globalAlpha:${value}`),
  });
  Object.defineProperty(canvasContext, "globalCompositeOperation", {
    set: (value) => canvasOps.push(`composite:${value}`),
  });
  Object.defineProperty(canvasContext, "filter", {
    set: (value) => canvasOps.push(`filter:${value}`),
  });
  vi.spyOn(HTMLCanvasElement.prototype, "toDataURL").mockReturnValue(
    "data:image/png;base64,test",
  );
  vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue(
    canvasContext as unknown as CanvasRenderingContext2D,
  );
  vi.stubGlobal("ResizeObserver", FakeResizeObserver);
  vi.stubGlobal("Path2D", FakePath2D);
  vi.stubGlobal("WebSocket", FakeWS);
  installFetch((url) => {
    if (url.includes("/tickets"))
      return { status: 201, body: { ticket: "t1" } };
    return { body: { content: "config: true", columns: [], rows: [] } };
  });
  mockNoVnc.instances = [];
  mockSearch.instances = [];
  mockTerminal.options = [];
  mockTerminal.instances = [];
  mockTerminal.keyHandlers = [];
  mockTerminal.dataHandlers = [];
  mockTerminal.oscHandlers = [];
  mockTerminal.rows = [];
  mockTerminal.writes = [];
  mockTerminal.failOpen = false;
  mockTerminal.disposed = 0;
});
afterEach(() => {
  useStreamChannelsStore().closeForConnection("c1");
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

const panels = [
  { name: "terminal", comp: TerminalPanel, status: true },
  { name: "terminal grid", comp: TerminalPanel, status: true },
  { name: "logs", comp: LogStreamPanel, status: true },
  { name: "metrics", comp: MetricsPanel, status: true },
  { name: "remote desktop", comp: RemoteDesktopPanel, status: true },
  { name: "query editor", comp: QueryEditorPanel, status: true },
  { name: "canvas", comp: CanvasPanel, status: true },
  { name: "code editor", comp: CodeEditorPanel, status: false },
];

describe("streaming stub panels", () => {
  for (const p of panels) {
    it(`${p.name} mounts and unmounts without throwing`, async () => {
      const w = mount(p.comp, { props, global: { plugins: [pinia] } });
      await flushPromises();
      expect(w.text()).not.toContain("Stub panel");
      if (p.status) expect(w.text()).toContain("Connecting");
      expect(() => w.unmount()).not.toThrow();
    });
  }

  it("reuses the open channel on remount (stream survives navigation away/back)", async () => {
    const first = mount(TerminalPanel, {
      props,
      global: { plugins: [pinia] },
    });
    await flushPromises();
    expect(streamSockets()).toHaveLength(1);
    streamSockets().at(-1)!.emit("open");
    first.unmount(); // navigate away — channel must persist

    const second = mount(TerminalPanel, {
      props,
      global: { plugins: [pinia] },
    });
    await flushPromises();
    expect(streamSockets()).toHaveLength(1); // no new socket — resumed
    second.unmount();
  });

  it("publishes the folder the shell reports for file panes to follow", async () => {
    const w = mount(TerminalPanel, { props, global: { plugins: [pinia] } });
    await flushPromises();
    const osc7 = mockTerminal.oscHandlers.find((h) => h.ident === 7)!;
    expect(osc7.fn("file://box/srv/my%20app")).toBe(true);
    expect(useShellFolderStore().folders.get(folderKey("c1", null))).toEqual({
      host: "box",
      path: "/srv/my app",
    });
    w.unmount();
  });

  it("types the shell hook only into a declared POSIX shell, and only when opted in", async () => {
    const prefs = useTerminalPreferences();
    const hooked = (socket: FakeWS) =>
      socket.sent.some((m) => m.includes(SHELL_INTEGRATION));
    async function openWith(config: Record<string, unknown>) {
      const w = mount(TerminalPanel, {
        props: { ...props, config },
        global: { plugins: [pinia] },
      });
      await flushPromises();
      const socket = streamSockets().at(-1)!;
      socket.emit("open");
      await flushPromises();
      const typed = hooked(socket);
      w.unmount();
      useStreamChannelsStore().closeForConnection("c1");
      return typed;
    }
    try {
      expect(await openWith({ shell: "posix" })).toBe(false);
      prefs.update({ shellIntegration: true });
      expect(await openWith({})).toBe(false);
      expect(await openWith({ shell: "posix" })).toBe(true);
    } finally {
      prefs.update({ shellIntegration: false });
    }
  });

  it("replaces a failed channel with a fresh ticket on remount", async () => {
    const first = mount(TerminalPanel, { props });
    await flushPromises();
    expect(streamSockets()).toHaveLength(1);
    streamSockets()[0].emit("error");
    first.unmount();

    const second = mount(TerminalPanel, { props });
    await flushPromises();
    expect(streamSockets()).toHaveLength(2);
    expect(streamSockets()[0].closed).toBe(true);
    second.unmount();
  });

  it("hands the confirm option down to every pane", async () => {
    const w = mount(TerminalPanel, {
      props: { ...props, config: { confirm: true } },
      global: { plugins: [pinia] },
    });
    await flushPromises();
    const panes = w.findAllComponents(TerminalPane);
    expect(panes.length).toBeGreaterThan(0);
    for (const pane of panes)
      expect((pane.props("config") as { confirm?: boolean }).confirm).toBe(
        true,
      );
    w.unmount();
  });

  it("sends terminal resize controls with the current theme", async () => {
    const w = mount(TerminalPanel, {
      props,
      global: { plugins: [pinia] },
    });
    await flushPromises();
    const socket = streamSockets()[0];
    socket.emit("open");
    await nextTick();
    await flushPromises();
    expect(
      socket.sent.some(
        (msg) =>
          msg.startsWith("\0") &&
          msg.includes('"type":"resize"') &&
          msg.includes('"theme":'),
      ),
    ).toBe(true);
    w.unmount();
  });

  it("sends no PTY resize while a divider is dragged and one per pane when it ends", async () => {
    const w = mount(TerminalPanel, {
      props: { ...props, config: { maxPanes: 3 } },
      attachTo: document.body,
    });
    await flushPromises();
    await w
      .get('button[aria-label="Split active pane right"]')
      .trigger("click");
    await flushPromises();
    for (const socket of streamSockets()) socket.emit("open");
    await flushPromises();
    const resizes = () =>
      streamSockets().map(
        (socket) =>
          socket.sent.filter((m) => m.includes('"type":"resize"')).length,
      );
    const before = resizes();
    const [left, right] = mockTerminal.instances.slice(-2);

    vi.useFakeTimers();
    try {
      for (let i = 1; i <= 30; i += 1) {
        touchLayoutDrag();
        left.refitsTo(80 - i, 24);
        right.refitsTo(80 + i, 24);
        vi.advanceTimersByTime(16);
      }
      vi.advanceTimersByTime(IDLE_END_MS - 20);
      expect(resizes()).toEqual(before);

      window.dispatchEvent(new Event("pointerup"));
      expect(resizes()).toEqual(before.map((n) => n + 1));
      vi.advanceTimersByTime(1_000);
      expect(resizes()).toEqual(before.map((n) => n + 1));
    } finally {
      vi.useRealTimers();
    }
    const last = streamSockets()[0]
      .sent.filter((m) => m.includes('"type":"resize"'))
      .at(-1)!;
    expect(last).toContain('"cols":50');
    w.unmount();
  });

  it("ends a drag whose pointerup was lost once it has been idle", async () => {
    const w = mount(TerminalPanel, { props, attachTo: document.body });
    await flushPromises();
    const socket = streamSockets()[0];
    socket.emit("open");
    await flushPromises();
    const count = () =>
      socket.sent.filter((m) => m.includes('"type":"resize"')).length;
    const before = count();
    vi.useFakeTimers();
    try {
      touchLayoutDrag();
      mockTerminal.instances.at(-1)!.refitsTo(100, 30);
      vi.advanceTimersByTime(IDLE_END_MS - 1);
      expect(count()).toBe(before);
      vi.advanceTimersByTime(1);
      expect(count()).toBe(before + 1);
    } finally {
      vi.useRealTimers();
    }
    w.unmount();
  });

  it("uses the shared loader for empty streaming panel states", async () => {
    for (const comp of [LogStreamPanel, CanvasPanel, TaskProgressPanel]) {
      const w = mount(comp, { props, global: { plugins: [pinia] } });
      await flushPromises();
      expect(w.find('[data-test="panel-loader"]').exists()).toBe(true);
      expect(w.text()).not.toContain("Waiting for");
      w.unmount();
      useStreamChannelsStore().closeForConnection("c1");
    }
  });

  it("replaces empty streaming loaders after the stream opens", async () => {
    const cases = [
      { comp: LogStreamPanel, text: "Waiting for log lines…" },
      { comp: CanvasPanel, text: "No canvas frames yet." },
      { comp: TaskProgressPanel, text: "No task output yet." },
    ];

    for (const current of cases) {
      const w = mount(current.comp, { props, global: { plugins: [pinia] } });
      await flushPromises();
      const socket = streamSockets().at(-1)!;
      socket.emit("open");
      await nextTick();
      await flushPromises();

      expect(w.find('[data-test="panel-loader"]').exists()).toBe(false);
      expect(w.text()).toContain(current.text);
      w.unmount();
      useStreamChannelsStore().closeForConnection("c1");
    }
  });

  it("renders canvas frames and sends pointer input", async () => {
    const w = mount(CanvasPanel, {
      props: {
        ...props,
        config: { interactive: true, pointer: true, keyboard: true },
      },
      global: { plugins: [pinia] },
    });
    await flushPromises();
    const socket = streamSockets()[0];
    socket.emit("open");
    socket.emit("message", {
      data: JSON.stringify({
        commands: [
          { type: "clear", color: "#000" },
          { type: "rect", x: 1, y: 2, width: 3, height: 4, fill: "#fff" },
          {
            type: "text",
            x: 50,
            y: 20,
            text: "centered",
            textAlign: "center",
            textBaseline: "middle",
          },
          { type: "text", x: 10, y: 40, text: "normal" },
        ],
        regions: [{ id: "button", x: 0, y: 0, width: 100, height: 100 }],
      }),
    });
    await canvasDrawn();
    expect(canvasOps).toContain("rect");
    expect(canvasOps).toContain("textAlign:center");
    expect(canvasOps.filter((op) => op.startsWith("textBaseline:"))).toContain(
      "textBaseline:middle",
    );

    const canvas = w.get('[data-test="canvas-panel-canvas"]');
    vi.spyOn(canvas.element, "getBoundingClientRect").mockReturnValue({
      left: 0,
      top: 0,
      width: 100,
      height: 100,
      right: 100,
      bottom: 100,
      x: 0,
      y: 0,
      toJSON: () => ({}),
    } as DOMRect);
    canvas.element.dispatchEvent(
      new MouseEvent("pointerdown", {
        clientX: 10,
        clientY: 10,
        button: 0,
        buttons: 1,
        bubbles: true,
      }),
    );
    canvas.element.dispatchEvent(
      new MouseEvent("click", {
        clientX: 10,
        clientY: 10,
        button: 0,
        buttons: 0,
        bubbles: true,
      }),
    );
    await nextTick();
    expect(socket.sent.some((msg) => msg.includes('"type":"pointer"'))).toBe(
      true,
    );
    expect(socket.sent.some((msg) => msg.includes('"regionId":"button"'))).toBe(
      true,
    );
    expect(
      socket.sent.some(
        (msg) => msg.includes('"type":"ready"') && msg.includes('"theme":'),
      ),
    ).toBe(true);
    expect(socket.sent.some((msg) => msg.includes('"event":"click"'))).toBe(
      false,
    );
    w.unmount();
  });

  it("coalesces canvas pointer moves to the latest animation frame", async () => {
    const rafCallbacks: FrameRequestCallback[] = [];
    vi.spyOn(window, "requestAnimationFrame").mockImplementation((callback) => {
      rafCallbacks.push(callback);
      return rafCallbacks.length;
    });
    vi.spyOn(window, "cancelAnimationFrame").mockImplementation(() => {});
    const w = mount(CanvasPanel, {
      props: {
        ...props,
        config: {
          width: 100,
          height: 100,
          scaleMode: "scroll",
          interactive: true,
          pointer: true,
        },
      },
      global: { plugins: [pinia] },
    });
    await flushPromises();
    const socket = streamSockets()[0];
    socket.emit("open");
    socket.emit("message", {
      data: JSON.stringify({
        commands: [{ type: "clear", color: "#000" }],
        regions: [{ id: "card", x: 0, y: 0, width: 800, height: 450 }],
      }),
    });
    rafCallbacks.splice(0).forEach((cb) => cb(0));

    const canvas = w.get('[data-test="canvas-panel-canvas"]');
    vi.spyOn(canvas.element, "getBoundingClientRect").mockReturnValue({
      left: 0,
      top: 0,
      width: 100,
      height: 100,
      right: 100,
      bottom: 100,
      x: 0,
      y: 0,
      toJSON: () => ({}),
    } as DOMRect);
    for (const x of [10, 20, 30])
      canvas.element.dispatchEvent(
        new MouseEvent("pointermove", {
          clientX: x,
          clientY: x,
          buttons: 1,
          bubbles: true,
        }),
      );

    expect(rafCallbacks).toHaveLength(1);
    expect(
      socket.sent.filter((msg) => msg.includes('"pointermove"')),
    ).toHaveLength(0);
    rafCallbacks[0]?.(0);
    const moves = socket.sent.filter((msg) => msg.includes('"pointermove"'));
    expect(moves).toHaveLength(1);
    expect(moves[0]).toContain('"x":30');
    expect(moves[0]).toContain('"regionId":"card"');
    w.unmount();
  });

  it("drops a pending canvas pointer move when the panel unmounts", async () => {
    const rafCallbacks: FrameRequestCallback[] = [];
    vi.spyOn(window, "requestAnimationFrame").mockImplementation((callback) => {
      rafCallbacks.push(callback);
      return rafCallbacks.length;
    });
    vi.spyOn(window, "cancelAnimationFrame").mockImplementation(() => {});
    const w = mount(CanvasPanel, {
      props: {
        ...props,
        config: {
          width: 100,
          height: 100,
          scaleMode: "scroll",
          interactive: true,
          pointer: true,
        },
      },
      global: { plugins: [pinia] },
    });
    await flushPromises();
    const socket = streamSockets()[0];
    socket.emit("open");
    socket.emit("message", {
      data: JSON.stringify({
        commands: [{ type: "clear", color: "#000" }],
        regions: [{ id: "card", x: 0, y: 0, width: 800, height: 450 }],
      }),
    });
    rafCallbacks.splice(0).forEach((cb) => cb(0));

    const canvas = w.get('[data-test="canvas-panel-canvas"]');
    vi.spyOn(canvas.element, "getBoundingClientRect").mockReturnValue({
      left: 0,
      top: 0,
      width: 100,
      height: 100,
      right: 100,
      bottom: 100,
      x: 0,
      y: 0,
      toJSON: () => ({}),
    } as DOMRect);
    for (const x of [10, 20, 30])
      canvas.element.dispatchEvent(
        new MouseEvent("pointermove", {
          clientX: x,
          clientY: x,
          buttons: 1,
          bubbles: true,
        }),
      );

    expect(rafCallbacks).toHaveLength(1);
    w.unmount();
    rafCallbacks[0]?.(0);
    expect(
      socket.sent.filter((msg) => msg.includes('"pointermove"')),
    ).toHaveLength(0);
  });

  it("sends one canvas resize event per burst of layout changes", async () => {
    const observers: ResizeObserverCallback[] = [];
    vi.stubGlobal(
      "ResizeObserver",
      class {
        constructor(cb: ResizeObserverCallback) {
          observers.push(cb);
        }
        observe() {}
        disconnect() {}
      },
    );
    const w = mount(CanvasPanel, {
      props: { ...props, config: { interactive: true } },
      global: { plugins: [pinia] },
    });
    await flushPromises();
    const socket = streamSockets()[0];
    socket.emit("open");
    await flushPromises();
    vi.useFakeTimers();
    const before = socket.sent.filter((m) => m.includes('"type":"resize"'));
    for (let i = 0; i < 5; i++) observers[0]?.([], {} as ResizeObserver);
    vi.advanceTimersByTime(500);
    const after = socket.sent.filter((m) => m.includes('"type":"resize"'));
    expect(after.length - before.length).toBe(1);
    vi.useRealTimers();
    vi.unstubAllGlobals();
    w.unmount();
  });

  it("treats non-interactive canvas panels as visualizations", async () => {
    const w = mount(CanvasPanel, {
      props: {
        ...props,
        config: { resizeEvents: true, ariaLabel: "Kubernetes service flow" },
      },
      global: { plugins: [pinia] },
    });
    await flushPromises();
    const canvas = w.get('[data-test="canvas-panel-canvas"]');
    expect(canvas.attributes("role")).toBe("img");
    expect(canvas.attributes("tabindex")).toBe("-1");
    expect(canvas.attributes("aria-label")).toBe("Kubernetes service flow");
    w.unmount();
  });

  it("prevents page scrolling for interactive canvas movement keys", async () => {
    const w = mount(CanvasPanel, {
      props: {
        ...props,
        config: { interactive: true, keyboard: true },
      },
      global: { plugins: [pinia] },
    });
    await flushPromises();
    const socket = streamSockets()[0];
    socket.emit("open");
    await flushPromises();

    const canvas = w.get<HTMLCanvasElement>(
      '[data-test="canvas-panel-canvas"]',
    ).element;
    const arrow = new KeyboardEvent("keydown", {
      key: "ArrowUp",
      code: "ArrowUp",
      cancelable: true,
      bubbles: true,
    });
    canvas.dispatchEvent(arrow);
    expect(arrow.defaultPrevented).toBe(true);

    const text = new KeyboardEvent("keydown", {
      key: "x",
      code: "KeyX",
      cancelable: true,
      bubbles: true,
    });
    canvas.dispatchEvent(text);
    expect(text.defaultPrevented).toBe(false);

    const modified = new KeyboardEvent("keydown", {
      key: "ArrowUp",
      code: "ArrowUp",
      ctrlKey: true,
      cancelable: true,
      bubbles: true,
    });
    canvas.dispatchEvent(modified);
    expect(modified.defaultPrevented).toBe(false);
    expect(socket.sent.some((msg) => msg.includes('"key":"ArrowUp"'))).toBe(
      true,
    );
    w.unmount();
  });

  it("uses declared canvas dimensions as a scrollable drawing surface", async () => {
    const w = mount(CanvasPanel, {
      props: {
        ...props,
        config: {
          width: 1600,
          height: 900,
          scaleMode: "scroll",
          interactive: true,
        },
      },
      global: { plugins: [pinia] },
    });
    await flushPromises();
    const socket = streamSockets()[0];
    socket.emit("open");
    await nextTick();
    await flushPromises();
    await nextTick();

    const viewport = w.get('[data-test="canvas-panel-viewport"]');
    expect(viewport.classes()).toContain("overflow-auto");
    expect(viewport.classes()).toContain("overscroll-contain");

    const canvas = w.get<HTMLCanvasElement>(
      '[data-test="canvas-panel-canvas"]',
    ).element;
    expect(canvas.style.width).toBe("1600px");
    expect(canvas.style.height).toBe("900px");
    expect(
      socket.sent.some(
        (msg) =>
          msg.includes('"type":"ready"') &&
          msg.includes('"width":1600') &&
          msg.includes('"height":900'),
      ),
    ).toBe(true);

    const wheel = new WheelEvent("wheel", {
      deltaY: 120,
      cancelable: true,
      bubbles: true,
    });
    canvas.dispatchEvent(wheel);
    expect(wheel.defaultPrevented).toBe(false);
    expect(socket.sent.some((msg) => msg.includes('"type":"wheel"'))).toBe(
      false,
    );
    w.unmount();
  });

  it("fits declared canvas dimensions without changing logical pointer coordinates", async () => {
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockReturnValue({
      left: 0,
      top: 0,
      width: 1000,
      height: 500,
      right: 1000,
      bottom: 500,
      x: 0,
      y: 0,
      toJSON: () => ({}),
    });
    const w = mount(CanvasPanel, {
      props: {
        ...props,
        config: {
          width: 1200,
          height: 800,
          scaleMode: "fit",
          interactive: true,
          pointer: true,
          wheelMode: "none",
        },
      },
      global: { plugins: [pinia] },
    });
    await flushPromises();
    const socket = streamSockets()[0];
    socket.emit("open");
    await nextTick();
    await flushPromises();
    await nextTick();

    const viewport = w.get('[data-test="canvas-panel-viewport"]');
    expect(viewport.classes()).toContain("place-items-center");
    const canvas = w.get<HTMLCanvasElement>(
      '[data-test="canvas-panel-canvas"]',
    ).element;
    expect(canvas.style.width).toBe("750px");
    expect(canvas.style.height).toBe("500px");
    expect(
      socket.sent.some(
        (msg) =>
          msg.includes('"type":"ready"') &&
          msg.includes('"width":1200') &&
          msg.includes('"height":800') &&
          msg.includes('"viewportWidth":1000') &&
          msg.includes('"viewportHeight":500') &&
          msg.includes('"scale":0.625'),
      ),
    ).toBe(true);

    vi.spyOn(canvas, "getBoundingClientRect").mockReturnValue({
      left: 125,
      top: 0,
      width: 750,
      height: 500,
      right: 875,
      bottom: 500,
      x: 125,
      y: 0,
      toJSON: () => ({}),
    });
    canvas.dispatchEvent(
      new PointerEvent("pointerdown", {
        clientX: 500,
        clientY: 250,
        bubbles: true,
        cancelable: true,
      }),
    );
    expect(
      socket.sent.some(
        (msg) =>
          msg.includes('"type":"pointer"') &&
          msg.includes('"x":600') &&
          msg.includes('"y":400'),
      ),
    ).toBe(true);
    w.unmount();
  });

  it("lets scroll-mode canvas plugins explicitly capture wheel input", async () => {
    const w = mount(CanvasPanel, {
      props: {
        ...props,
        config: {
          width: 1600,
          height: 900,
          scaleMode: "scroll",
          interactive: true,
          wheelMode: "capture",
        },
      },
      global: { plugins: [pinia] },
    });
    await flushPromises();
    const socket = streamSockets()[0];
    socket.emit("open");
    await flushPromises();

    const canvas = w.get<HTMLCanvasElement>(
      '[data-test="canvas-panel-canvas"]',
    ).element;
    const wheel = new WheelEvent("wheel", {
      deltaY: 120,
      cancelable: true,
      bubbles: true,
    });
    canvas.dispatchEvent(wheel);

    expect(wheel.defaultPrevented).toBe(true);
    expect(socket.sent.some((msg) => msg.includes('"type":"wheel"'))).toBe(
      true,
    );
    w.unmount();
  });

  it("supports modifier-only canvas wheel input", async () => {
    const w = mount(CanvasPanel, {
      props: {
        ...props,
        config: {
          width: 1600,
          height: 900,
          scaleMode: "scroll",
          interactive: true,
          wheelMode: "modified",
        },
      },
      global: { plugins: [pinia] },
    });
    await flushPromises();
    const socket = streamSockets()[0];
    socket.emit("open");
    await flushPromises();

    const canvas = w.get<HTMLCanvasElement>(
      '[data-test="canvas-panel-canvas"]',
    ).element;
    const plain = new WheelEvent("wheel", {
      deltaY: 120,
      cancelable: true,
      bubbles: true,
    });
    canvas.dispatchEvent(plain);
    expect(plain.defaultPrevented).toBe(false);
    expect(socket.sent.some((msg) => msg.includes('"type":"wheel"'))).toBe(
      false,
    );

    const modified = new WheelEvent("wheel", {
      deltaY: -80,
      ctrlKey: true,
      cancelable: true,
      bubbles: true,
    });
    canvas.dispatchEvent(modified);
    expect(modified.defaultPrevented).toBe(true);
    expect(socket.sent.some((msg) => msg.includes('"type":"wheel"'))).toBe(
      true,
    );
    w.unmount();
  });

  it("can disable canvas wheel input on responsive interactive surfaces", async () => {
    const w = mount(CanvasPanel, {
      props: {
        ...props,
        config: { interactive: true, wheelMode: "none" },
      },
      global: { plugins: [pinia] },
    });
    await flushPromises();
    const socket = streamSockets()[0];
    socket.emit("open");
    await flushPromises();

    const canvas = w.get<HTMLCanvasElement>(
      '[data-test="canvas-panel-canvas"]',
    ).element;
    const wheel = new WheelEvent("wheel", {
      deltaY: 120,
      cancelable: true,
      bubbles: true,
    });
    canvas.dispatchEvent(wheel);
    expect(wheel.defaultPrevented).toBe(false);
    expect(socket.sent.some((msg) => msg.includes('"type":"wheel"'))).toBe(
      false,
    );
    w.unmount();
  });

  it("does not leak canvas alpha between frames", async () => {
    const w = mount(CanvasPanel, {
      props: {
        ...props,
        config: { interactive: true },
      },
      global: { plugins: [pinia] },
    });
    await flushPromises();
    const socket = streamSockets()[0];
    socket.emit("open");
    socket.emit("message", {
      data: JSON.stringify({
        commands: [
          { type: "clear", color: "#020617" },
          { type: "circle", x: 10, y: 10, radius: 5, fill: "#fff", alpha: 0.2 },
        ],
      }),
    });
    socket.emit("message", {
      data: JSON.stringify({
        commands: [
          { type: "clear", color: "#020617" },
          { type: "rect", x: 1, y: 1, width: 10, height: 10, fill: "#fff" },
        ],
      }),
    });
    await canvasDrawn();
    const alphaOps = canvasOps.filter((op) => op.startsWith("globalAlpha:"));
    expect(alphaOps).toContain("globalAlpha:0.2");
    expect(alphaOps.at(-1)).toBe("globalAlpha:1");
    w.unmount();
  });

  it("ignores invalid canvas paths without breaking later commands", async () => {
    const w = mount(CanvasPanel, {
      props: { ...props, config: { interactive: true } },
      global: { plugins: [pinia] },
    });
    await flushPromises();
    const socket = streamSockets()[0];
    socket.emit("open");
    expect(() =>
      socket.emit("message", {
        data: JSON.stringify({
          commands: [
            { type: "path", d: "bad path", fill: "#fff" },
            { type: "rect", x: 1, y: 1, width: 10, height: 10, fill: "#fff" },
          ],
          regions: [{ id: "bad", shape: "path", d: "bad path" }],
        }),
      }),
    ).not.toThrow();
    await canvasDrawn();
    expect(canvasOps).toContain("rect");
    w.unmount();
  });

  it("rerenders the latest canvas frame when an image finishes loading", async () => {
    let imageComplete = false;
    let imageOnload: (() => void) | undefined;
    vi.stubGlobal(
      "Image",
      class {
        get complete() {
          return imageComplete;
        }
        naturalWidth = 16;
        naturalHeight = 16;
        width = 16;
        height = 16;
        get onload() {
          return imageOnload;
        }
        set onload(fn: (() => void) | undefined) {
          imageOnload = fn;
        }
        onerror?: () => void;
        crossOrigin = "";
        src = "";
      },
    );
    const w = mount(CanvasPanel, {
      props: { ...props, config: { interactive: true } },
      global: { plugins: [pinia] },
    });
    await flushPromises();
    const socket = streamSockets()[0];
    socket.emit("open");
    socket.emit("message", {
      data: JSON.stringify({
        commands: [
          { type: "clear", color: "#020617" },
          { type: "image", src: "https://example.test/image.png", x: 4, y: 5 },
        ],
      }),
    });
    await canvasDrawn();
    expect(canvasOps).not.toContain("drawImage");
    expect(imageOnload).toBeDefined();
    imageComplete = true;
    imageOnload?.();
    await nextTick();
    expect(canvasOps).toContain("drawImage");
    w.unmount();
  });

  it("renders expanded canvas 2d commands and sends renderer responses", async () => {
    vi.stubGlobal(
      "ImageData",
      class {
        data: Uint8ClampedArray;
        width: number;
        height: number;
        constructor(data: Uint8ClampedArray, width: number, height: number) {
          this.data = data;
          this.width = width;
          this.height = height;
        }
      },
    );
    const w = mount(CanvasPanel, {
      props: {
        ...props,
        config: { interactive: true, pointer: true, keyboard: true },
      },
      global: { plugins: [pinia] },
    });
    await flushPromises();
    const socket = streamSockets()[0];
    socket.emit("open");
    socket.emit("message", {
      data: JSON.stringify({
        commands: [
          {
            type: "gradient",
            id: "g1",
            kind: "linear",
            x0: 0,
            y0: 0,
            x1: 100,
            y1: 0,
            stops: [
              { offset: 0, color: "#000" },
              { offset: 1, color: "#fff" },
            ],
          },
          { type: "style", fillId: "g1", stroke: "#fff", lineWidth: 2 },
          { type: "lineDash", segments: [4, 2], offset: 1 },
          { type: "shadow", color: "#000", blur: 8, offsetX: 2, offsetY: 3 },
          {
            type: "clear",
            color: "#111827",
            x: 8,
            y: 9,
            width: 10,
            height: 11,
          },
          {
            type: "cursor",
            value: "crosshair",
          },
          {
            type: "clip",
            shape: "rect",
            x: 0,
            y: 0,
            width: 200,
            height: 120,
            radii: { topLeft: 4, topRight: 8, bottomRight: 12 },
          },
          {
            type: "rect",
            x: 12,
            y: 14,
            width: 100,
            height: 48,
            radii: { topLeft: 10, topRight: 14, bottomLeft: 6 },
            fill: "#111827",
          },
          {
            type: "arc",
            x: 50,
            y: 50,
            radius: 20,
            startAngle: 0,
            endAngle: Math.PI,
          },
          {
            type: "quadraticCurve",
            x0: 0,
            y0: 0,
            cpx: 20,
            cpy: 60,
            x: 80,
            y: 10,
            stroke: "#fff",
            fill: false,
          },
          {
            type: "bezierCurve",
            x0: 0,
            y0: 0,
            cp1x: 10,
            cp1y: 20,
            cp2x: 40,
            cp2y: 30,
            x: 80,
            y: 20,
            stroke: "#fff",
            fill: false,
          },
          {
            type: "textBox",
            x: 10,
            y: 10,
            width: 80,
            text: "Wrapped canvas label",
            lineHeight: 16,
            height: 52,
            padding: 6,
            maxLines: 1,
            ellipsis: "...",
            verticalAlign: "middle",
            background: "#020617",
            radius: 8,
          },
          {
            type: "textBox",
            x: 20,
            y: 60,
            width: 160,
            text: "Centered",
            textAlign: "center",
          },
          {
            type: "fillText",
            x: 22,
            y: 120,
            text: "Fill command",
          },
          {
            type: "strokeText",
            x: 22,
            y: 140,
            text: "Stroke command",
            stroke: "#fff",
          },
          { type: "focusRegion", id: "action" },
          { type: "announce", text: "Action focused", mode: "assertive" },
          { type: "measureText", requestId: "m1", text: "Measure me" },
          {
            type: "imageData",
            x: 1,
            y: 1,
            width: 1,
            height: 1,
            data: [255, 0, 0, 255],
          },
          { type: "snapshot", requestId: "s1", mime: "image/png" },
        ],
        regions: [
          {
            id: "action",
            x: 20,
            y: 20,
            width: 80,
            height: 40,
            label: "Action region",
          },
        ],
      }),
    });
    await canvasDrawn();
    await new Promise((resolve) => window.setTimeout(resolve, 0));

    for (const op of [
      "linearGradient",
      "lineDash:4,2",
      "clearRect:8:9:10:11",
      "clip",
      "arc",
      "quadraticCurveTo",
      "bezierCurveTo",
      "measureText:Measure me",
      "fillText:Centered:100:60",
      "fillText:Fill command:22:120",
      "strokeText:Stroke command:22:140",
      "putImageData",
    ]) {
      expect(canvasOps).toContain(op);
    }
    const canvas = w.get('[data-test="canvas-panel-canvas"]');
    expect((canvas.element as HTMLCanvasElement).style.cursor).toBe(
      "crosshair",
    );
    expect(canvas.attributes("aria-description")).toBe("Action region");
    expect(w.text()).toContain("Action focused");
    expect(
      socket.sent.some((msg) => msg.includes('"type":"textMetrics"')),
    ).toBe(true);
    expect(socket.sent.some((msg) => msg.includes('"requestId":"m1"'))).toBe(
      true,
    );
    expect(socket.sent.some((msg) => msg.includes('"type":"snapshot"'))).toBe(
      true,
    );
    expect(socket.sent.some((msg) => msg.includes('"requestId":"s1"'))).toBe(
      true,
    );
    w.unmount();
  });

  it("draws queued canvas frames in order on one animation frame, and none while hidden", async () => {
    const shown = ref(true);
    const Host = defineComponent({
      setup: () => () =>
        h(KeepAlive, null, [
          shown.value
            ? h(CanvasPanel, { ...props, config: { interactive: true } })
            : null,
        ]),
    });
    const w = mount(Host, { global: { plugins: [pinia] } });
    await flushPromises();
    const socket = streamSockets()[0];
    socket.emit("open");
    const rects = () => canvasOps.filter((op) => op === "rect").length;
    const frame = (x: number) =>
      socket.emit("message", {
        data: JSON.stringify({
          commands: [
            { type: "rect", x, y: 0, width: 1, height: 1, fill: "#fff" },
          ],
        }),
      });

    canvasOps.length = 0;
    for (const x of [1, 2, 3]) frame(x);
    expect(rects()).toBe(0);
    await canvasDrawn();
    expect(rects()).toBe(3);

    shown.value = false;
    await nextTick();
    canvasOps.length = 0;
    frame(4);
    frame(5);
    await canvasDrawn();
    expect(rects()).toBe(0);

    shown.value = true;
    await nextTick();
    await canvasDrawn();
    expect(rects()).toBe(2);
    w.unmount();
  });

  describe("a hidden canvas backlog", () => {
    async function hiddenCanvas() {
      const shown = ref(true);
      const Host = defineComponent({
        setup: () => () =>
          h(KeepAlive, null, [
            shown.value
              ? h(CanvasPanel, { ...props, config: { interactive: true } })
              : null,
          ]),
      });
      const w = mount(Host, { global: { plugins: [pinia] } });
      await flushPromises();
      const socket = streamSockets()[0];
      socket.emit("open");
      shown.value = false;
      await nextTick();
      canvasOps.length = 0;
      const send = (commands: unknown[]) =>
        socket.emit("message", { data: JSON.stringify({ commands }) });
      const rect = (x: number) => ({
        type: "rect",
        x,
        y: 0,
        width: 1,
        height: 1,
        fill: "#fff",
      });
      const show = async () => {
        shown.value = true;
        await nextTick();
      };
      const replies = (type: string) =>
        socket.sent.filter((m) => m.includes(`"type":"${type}"`)).length;
      return { w, send, rect, show, replies, socket };
    }

    it("answers a request at once, with the drawing before it, while hidden", async () => {
      const { w, send, rect, replies } = await hiddenCanvas();
      send([rect(1)]);
      send([{ type: "measureText", requestId: "m", text: "hi" }]);
      expect(replies("textMetrics")).toBe(1);
      expect(canvasOps.filter((op) => op === "rect")).toHaveLength(1);
      w.unmount();
    });

    it("keeps only the drawing after the newest clear of a long backlog", async () => {
      const { w, send, rect, show, replies } = await hiddenCanvas();
      // A visible-sized burst that overflows the cap while hidden.
      for (let i = 0; i < 300; i++) send([rect(i)]);
      send([{ type: "clear", color: "#000" }, rect(999)]);
      for (let i = 0; i < 300; i++) send([rect(i)]);
      await show();
      for (let i = 0; i < 20; i++) await canvasDrawn();
      expect(canvasOps.filter((op) => op === "rect")).toHaveLength(301);
      expect(replies("textMetrics")).toBe(0);
      w.unmount();
    });

    it("drops a backlog with no clear and asks the plugin to repaint when shown", async () => {
      const { w, send, rect, show, socket } = await hiddenCanvas();
      for (let i = 0; i < 600; i++) send([rect(i)]);
      const resizes = () =>
        socket.sent.filter((m) => m.includes('"type":"resize"')).length;
      const before = resizes();
      // What the canvas had done when the resize went out.
      let opsAtResize: string[] = [];
      const send0 = socket.send.bind(socket);
      socket.send = (data: string) => {
        if (data.includes('"type":"resize"')) opsAtResize = [...canvasOps];
        send0(data);
      };
      await show();
      for (let i = 0; i < 5; i++) await canvasDrawn();
      expect(canvasOps.filter((op) => op === "rect").length).toBeLessThan(600);
      expect(resizes()).toBe(before + 1);
      expect(opsAtResize.some((op) => op.startsWith("clearRect"))).toBe(true);
      w.unmount();
    });

    it("keeps a frame's error until a full repaint draws cleanly", async () => {
      const { w, send, rect, show } = await hiddenCanvas();
      await show();
      send([rect(-1)]);
      await canvasDrawn();
      await nextTick();
      expect(w.text()).toContain("Invalid canvas frame");
      send([rect(1)]);
      await canvasDrawn();
      await nextTick();
      expect(w.text()).toContain("Invalid canvas frame");
      send([{ type: "clear", color: "#000" }, rect(2)]);
      await canvasDrawn();
      await nextTick();
      expect(w.text()).not.toContain("Invalid canvas frame");
      w.unmount();
    });

    it("replays a backlog over several animation frames, and a bad frame spares the rest", async () => {
      const { w, send, rect, show } = await hiddenCanvas();
      for (let i = 0; i < 60; i++) send([rect(i)]);
      send([rect(-1), { type: "measureText", requestId: "m", text: "x" }]);
      for (let i = 60; i < 120; i++) send([rect(i)]);
      await show();
      await canvasDrawn();
      const first = canvasOps.filter((op) => op === "rect").length;
      expect(first).toBeGreaterThan(0);
      expect(first).toBeLessThan(120);
      for (let i = 0; i < 5; i++) await canvasDrawn();
      expect(canvasOps.filter((op) => op === "rect")).toHaveLength(120);
      w.unmount();
    });
  });

  it("throttles repeated canvas snapshots unless explicitly disabled", async () => {
    vi.spyOn(performance, "now")
      .mockReturnValueOnce(1000)
      .mockReturnValueOnce(1010)
      .mockReturnValueOnce(1020)
      .mockReturnValueOnce(1030);
    const w = mount(CanvasPanel, {
      props: {
        ...props,
        config: { interactive: true },
      },
      global: { plugins: [pinia] },
    });
    await flushPromises();
    const socket = streamSockets()[0];
    socket.emit("open");
    for (const command of [
      { type: "snapshot", requestId: "same", mime: "image/png" },
      { type: "snapshot", requestId: "same", mime: "image/png" },
      {
        type: "snapshot",
        requestId: "unthrottled",
        mime: "image/png",
        minIntervalMs: 0,
      },
      {
        type: "snapshot",
        requestId: "unthrottled",
        mime: "image/png",
        minIntervalMs: 0,
      },
    ]) {
      socket.emit("message", { data: JSON.stringify({ commands: [command] }) });
    }
    await canvasDrawn();

    const snapshots = socket.sent.filter((msg) =>
      msg.includes('"type":"snapshot"'),
    );
    expect(
      snapshots.filter((msg) => msg.includes('"requestId":"same"')),
    ).toHaveLength(1);
    expect(
      snapshots.filter((msg) => msg.includes('"requestId":"unthrottled"')),
    ).toHaveLength(2);
    w.unmount();
  });

  it("opens independent terminal channels for split panes on the same stream route", async () => {
    const w = mount(TerminalPanel, {
      props: { ...props, config: { maxPanes: 2, zoom: true, search: true } },
    });
    await flushPromises();
    expect(w.findAll("[data-terminal-grid-pane]")).toHaveLength(1);
    expect(streamSockets()).toHaveLength(1);

    await w
      .get('button[aria-label="Split active pane right"]')
      .trigger("click");
    await flushPromises();

    expect(w.findAll("[data-terminal-grid-pane]")).toHaveLength(2);
    expect(streamSockets()).toHaveLength(2);
    expect(new Set(streamSockets().map((ws) => ws.url)).size).toBe(1);
    expect(
      w
        .findAll("button")
        .filter((button) =>
          button.attributes("aria-label")?.startsWith("Split active pane"),
        ),
    ).toHaveLength(2);

    await w
      .get('[aria-label="Shell 2 (active)"] button[aria-label="Close pane"]')
      .trigger("click");
    await flushPromises();

    expect(w.findAll("[data-terminal-grid-pane]")).toHaveLength(1);
    expect(streamSockets().filter((ws) => ws.closed)).toHaveLength(1);
    w.unmount();
  });

  it("splits, closes and cycles grid panes from the keyboard", async () => {
    const w = mount(TerminalPanel, {
      props: { ...props, config: { maxPanes: 3 } },
      attachTo: document.body,
    });
    await flushPromises();
    const press = (code: string, key: string) =>
      !mockTerminal.keyHandlers.at(-1)!(
        new KeyboardEvent("keydown", {
          code,
          key,
          ctrlKey: true,
          shiftKey: true,
        }),
      );
    const panes = () => w.findAll("[data-terminal-grid-pane]");
    const active = () =>
      panes().findIndex((pane) =>
        pane.attributes("aria-label")?.endsWith("(active)"),
      );

    expect(press("KeyD", "D")).toBe(true);
    await flushPromises();
    expect(panes()).toHaveLength(2);
    expect(w.get("[data-terminal-grid-split]").attributes()).toMatchObject({
      "data-terminal-grid-split": "horizontal",
    });
    expect(active()).toBe(1);

    expect(press("KeyE", "E")).toBe(true);
    await flushPromises();
    expect(panes()).toHaveLength(3);
    expect(active()).toBe(2);

    expect(press("BracketRight", "}")).toBe(true);
    await flushPromises();
    expect(active()).toBe(0);
    expect(press("BracketLeft", "{")).toBe(true);
    await flushPromises();
    expect(active()).toBe(2);

    expect(press("KeyX", "X")).toBe(true);
    await flushPromises();
    expect(panes()).toHaveLength(2);
    w.unmount();
  });

  it("lets any terminal split from the keyboard, up to its session cap", async () => {
    const w = mount(TerminalPanel, {
      props: { ...props, config: { maxPanes: 1 } },
    });
    await flushPromises();
    const split = () =>
      mockTerminal.keyHandlers.at(-1)!(
        new KeyboardEvent("keydown", {
          code: "KeyD",
          key: "D",
          ctrlKey: true,
          shiftKey: true,
        }),
      );
    expect(split()).toBe(false);
    await flushPromises();
    expect(w.findAll("[data-terminal-grid-pane]")).toHaveLength(1);
    const blocked = w.get('button[aria-label="Split active pane right"]');
    expect(blocked.attributes("aria-disabled")).toBe("true");
    await blocked.trigger("click");
    await flushPromises();
    expect(w.findAll("[data-terminal-grid-pane]")).toHaveLength(1);
    w.unmount();

    const open = mount(TerminalPanel, { props });
    await flushPromises();
    split();
    await flushPromises();
    expect(open.findAll("[data-terminal-grid-pane]")).toHaveLength(2);
    open.unmount();
  });

  const typed = (socket: FakeWS) =>
    socket.sent.filter((msg) => !msg.startsWith("\0"));

  async function splitGrid(open = true) {
    const w = mount(TerminalPanel, {
      props: { ...props, config: { maxPanes: 3 } },
      attachTo: document.body,
    });
    await flushPromises();
    await w
      .get('button[aria-label="Split active pane right"]')
      .trigger("click");
    await flushPromises();
    if (open) for (const socket of streamSockets()) socket.emit("open");
    await flushPromises();
    const toggle = w.get('button[aria-label="Broadcast input to all panes"]');
    // The split leaves the new, second pane active.
    const [left, right] = mockTerminal.instances.slice(-2);
    return { w, toggle, left, right };
  }

  it("broadcasts what the user types in the active pane while broadcast is on", async () => {
    const { w, toggle, right } = await splitGrid();
    const [first, second] = streamSockets();

    right.userTypes("a");
    expect(typed(second)).toEqual(["a"]);
    expect(typed(first)).toEqual([]);

    await toggle.trigger("click");
    expect(toggle.attributes("aria-pressed")).toBe("true");
    expect(w.text()).toContain("Broadcasting to 2 panes");
    expect(w.findAll('[data-test="terminal-broadcasting"]')).toHaveLength(2);
    expect(w.get('[aria-live="assertive"]').text()).toBe(
      "Broadcast on: typing goes to all 2 panes",
    );
    const frames = w.findAll("[data-terminal-grid-pane]");
    expect(
      frames.every((f) => f.classes().includes("after:ring-amber-500")),
    ).toBe(true);
    right.userTypes("ls\r");
    expect(typed(second)).toEqual(["a", "ls\r"]);
    expect(typed(first)).toEqual(["ls\r"]);

    await w
      .get('[data-test="terminal-broadcast-banner"]')
      .get("button")
      .trigger("click");
    expect(w.find('[data-test="terminal-broadcast-banner"]').exists()).toBe(
      false,
    );
    expect(toggle.attributes("aria-pressed")).toBe("false");
    expect(
      w
        .findAll("[data-terminal-grid-pane]")
        .some((f) => f.classes().includes("after:ring-amber-500")),
    ).toBe(false);
    expect(w.get('[aria-live="assertive"]').text()).toBe("Broadcast off");
    right.userTypes("b");
    expect(typed(first)).toEqual(["ls\r"]);
    w.unmount();
  });

  it("never broadcasts terminal replies or input from a pane the user is not in", async () => {
    const { w, toggle, left, right } = await splitGrid();
    const [first, second] = streamSockets();
    await toggle.trigger("click");

    right.answers("\x1b[?1;2c");
    right.answers("\x1b[O");
    expect(typed(second)).toEqual(["\x1b[?1;2c", "\x1b[O"]);
    expect(typed(first)).toEqual([]);

    left.userTypes("x");
    left.answers("\x1b[12;1R");
    expect(typed(first)).toEqual(["x", "\x1b[12;1R"]);
    expect(typed(second)).toEqual(["\x1b[?1;2c", "\x1b[O"]);
    w.unmount();
  });

  it("holds broadcast input for a pane still connecting and delivers all of it", async () => {
    const { w, toggle, right } = await splitGrid(false);
    const [first, second] = streamSockets();
    second.emit("open");
    await flushPromises();
    await toggle.trigger("click");

    right.userTypes("echo hi\r");
    expect(typed(first)).toEqual([]);
    first.emit("open");
    await flushPromises();
    expect(typed(first)).toEqual(["echo hi\r"]);
    w.unmount();
  });

  it("asks once before a multi-line paste runs in every broadcast pane", async () => {
    const { w, toggle, left, right } = await splitGrid();
    const confirm = mount(ConfirmDialog, { attachTo: document.body });
    const [first, second] = streamSockets();
    right.modes.bracketedPasteMode = true;
    left.modes.bracketedPasteMode = false;
    await toggle.trigger("click");
    const host = w.findAll(".xterm-host").at(-1)!.element;
    const paste = (text: string) => {
      const event = new Event("paste", { bubbles: true, cancelable: true });
      Object.defineProperty(event, "clipboardData", {
        value: { getData: () => text },
      });
      host.querySelector("textarea")!.dispatchEvent(event);
    };

    paste("pwd");
    expect(typed(second)).toEqual(["\x1b[200~pwd\x1b[201~"]);
    expect(typed(first)).toEqual(["pwd"]);

    paste("rm a\nrm b\n");
    await flushPromises();
    expect(typed(second)).toEqual(["\x1b[200~pwd\x1b[201~"]);
    expect(document.body.textContent).toContain(
      "these 2 lines will be pasted into all 2 panes",
    );
    const accept = [...document.body.querySelectorAll("button")].find(
      (button) => button.textContent?.trim() === "Paste",
    )!;
    accept.click();
    await flushPromises();
    expect(typed(second)).toEqual([
      "\x1b[200~pwd\x1b[201~",
      "\x1b[200~rm a\rrm b\r\x1b[201~",
    ]);
    // Each pane frames the paste for its own paste mode.
    expect(typed(first)).toEqual(["pwd", "rm a\rrm b\r"]);
    confirm.unmount();
    w.unmount();
  });

  it("drops broadcast input for a pane whose session dropped instead of replaying it into the next shell", async () => {
    const { w, toggle, left, right } = await splitGrid();
    const [first, second] = streamSockets();
    await toggle.trigger("click");
    first.emit("close", { code: 1006 });
    await flushPromises();

    right.userTypes("cd /tmp\r");
    await flushPromises();
    expect(w.text()).toContain("Broadcast input not delivered");

    const reconnect = w
      .findAll("button")
      .find((button) => button.text().includes("Reconnect"));
    await reconnect?.trigger("click");
    await flushPromises();
    const fresh = streamSockets().filter(
      (ws) => !ws.closed && ws !== first && ws !== second,
    );
    expect(fresh).toHaveLength(1);
    right.userTypes("echo mirrored\r");
    // The pane's own typing while it reconnects still reaches the new shell.
    left.userTypes("echo own\r");
    fresh[0].emit("open");
    await flushPromises();
    expect(typed(fresh[0])).toEqual(["echo own\r"]);
    expect(w.text()).not.toContain("Broadcast input not delivered");

    right.userTypes("pwd\r");
    await flushPromises();
    expect(typed(fresh[0])).toEqual(["echo own\r", "pwd\r"]);
    w.unmount();
  });

  it("focuses the neighbouring pane when a pane closes", async () => {
    const w = mount(TerminalPanel, {
      props: { ...props, config: { maxPanes: 3 } },
      attachTo: document.body,
    });
    await flushPromises();
    for (let i = 0; i < 2; i += 1) {
      await w
        .get('button[aria-label="Split active pane right"]')
        .trigger("click");
      await flushPromises();
    }
    const focus = mockTerminal.instances.slice(-3).map((instance) => {
      const spy = vi.fn();
      (instance as unknown as { focus: () => void }).focus = spy;
      return spy;
    });
    const panes = w.findAll("[data-terminal-grid-pane]");
    await panes[1].trigger("pointerdown");
    await flushPromises();
    focus.forEach((spy) => spy.mockClear());

    await w
      .get(
        '[data-terminal-grid-pane][aria-label$="(active)"] button[aria-label="Close pane"]',
      )
      .trigger("click");
    await flushPromises();

    expect(focus[2]).toHaveBeenCalled();
    expect(focus[0]).not.toHaveBeenCalled();
    expect(
      w
        .get('[data-terminal-grid-pane][aria-label$="(active)"]')
        .attributes("data-pane-id"),
    ).toBe(panes[2].attributes("data-pane-id"));
    w.unmount();
  });

  it("starts a reset workspace on a fresh pane with its own live stream", async () => {
    const w = mount(TerminalPanel, {
      props: { ...props, config: { maxPanes: 3 } },
    });
    await flushPromises();
    const [before] = streamSockets();
    before.emit("open");
    await flushPromises();

    await w
      .get('button[aria-label="Reset terminal workspace"]')
      .trigger("click");
    await flushPromises();

    expect(before.closed).toBe(true);
    const fresh = streamSockets().filter((ws) => !ws.closed);
    expect(fresh).toHaveLength(1);
    expect(fresh[0]).not.toBe(before);
    expect(w.findAll("[data-terminal-grid-pane]")).toHaveLength(1);
    w.unmount();
  });

  it("stops the WebGL cursor blink before releasing the renderer", async () => {
    mockWebgl.blinkAtDispose = [];
    const w = mount(TerminalPanel, { props });
    await flushPromises();
    const term = mockTerminal.instances.at(-1) as unknown as {
      addons: Array<{ owner?: unknown }>;
    };
    expect(term.addons.some((addon) => "owner" in addon)).toBe(true);
    w.unmount();
    expect(mockWebgl.blinkAtDispose).toEqual([false]);
  });

  it("keeps running terminals mounted when the grid splits and closes", async () => {
    const w = mount(TerminalPanel, {
      props: { ...props, config: { maxPanes: 3 } },
    });
    await flushPromises();
    expect(mockTerminal.options).toHaveLength(1);

    const splitRight = w.get('button[aria-label="Split active pane right"]');
    await splitRight.trigger("click");
    await flushPromises();
    await w.get('button[aria-label="Split active pane down"]').trigger("click");
    await flushPromises();
    expect(mockTerminal.options).toHaveLength(3);
    expect(w.findAll("[data-terminal-grid-pane] .xterm-host")).toHaveLength(3);

    await w
      .get(
        '[data-terminal-grid-pane][aria-label$="(active)"] button[aria-label="Close pane"]',
      )
      .trigger("click");
    await flushPromises();
    expect(mockTerminal.options).toHaveLength(3);
    expect(w.findAll("[data-terminal-grid-pane] .xterm-host")).toHaveLength(2);
    w.unmount();
  });

  it("restores grid panes and re-attaches their channels after a remount", async () => {
    const first = mount(TerminalPanel, {
      props: { ...props, config: { maxPanes: 3 } },
    });
    await flushPromises();
    await first
      .get('button[aria-label="Split active pane right"]')
      .trigger("click");
    await flushPromises();
    expect(streamSockets()).toHaveLength(2);
    first.unmount();

    const second = mount(TerminalPanel, {
      props: { ...props, config: { maxPanes: 3 } },
    });
    await flushPromises();
    expect(second.findAll("[data-terminal-grid-pane]")).toHaveLength(2);
    expect(streamSockets()).toHaveLength(2);
    expect(streamSockets().some((ws) => ws.closed)).toBe(false);
    second.unmount();
  });

  it("shows one terminal and disables split controls when terminal recording is mandatory", async () => {
    const w = mount(TerminalPanel, {
      props: {
        ...props,
        recording: {
          class: "terminal",
          policy: "auto",
          authoritative: true,
        },
      },
    });
    await flushPromises();

    expect(w.text()).not.toContain(
      "Split terminal workspaces are disabled when terminal recording is mandatory.",
    );
    expect(w.findAll("[data-terminal-grid-pane]")).toHaveLength(1);
    expect(w.text()).toContain("REC");
    expect(
      w
        .get('button[aria-label="Split active pane right"]')
        .attributes("aria-disabled"),
    ).toBe("true");
    expect(streamSockets()).toHaveLength(1);
    w.unmount();
  });

  it("keeps repeated same-axis splits evenly distributed", async () => {
    const horizontal = mount(TerminalPanel, {
      props: { ...props, config: { maxPanes: 4 } },
    });
    await flushPromises();

    const splitRight = horizontal
      .findAll("button")
      .find(
        (button) =>
          button.attributes("aria-label") === "Split active pane right",
      )!;

    await splitRight.trigger("click");
    await flushPromises();
    await splitRight.trigger("click");
    await flushPromises();

    expect(horizontal.findAll("[data-terminal-grid-pane]")).toHaveLength(3);
    expect(
      horizontal
        .findAll("[data-terminal-grid-panel-size]")
        .map((panel) => panel.attributes("data-terminal-grid-panel-size")),
    ).toEqual(["33.3333", "33.3333", "33.3334"]);
    horizontal.unmount();
    useTerminalWorkspaceStore().reset();

    const vertical = mount(TerminalPanel, {
      props: { ...props, config: { maxPanes: 4 } },
    });
    await flushPromises();

    const splitDown = vertical
      .findAll("button")
      .find(
        (button) =>
          button.attributes("aria-label") === "Split active pane down",
      )!;

    await splitDown.trigger("click");
    await flushPromises();
    await splitDown.trigger("click");
    await flushPromises();

    expect(vertical.findAll("[data-terminal-grid-pane]")).toHaveLength(3);
    expect(
      vertical
        .findAll("[data-terminal-grid-panel-size]")
        .map((panel) => panel.attributes("data-terminal-grid-panel-size")),
    ).toEqual(["33.3333", "33.3333", "33.3334"]);
    vertical.unmount();
  });

  it("preserves manually resized split sizes", async () => {
    const w = mount(TerminalPanel, {
      props: { ...props, config: { maxPanes: 2 } },
    });
    await flushPromises();

    await w
      .findAll("button")
      .find(
        (button) =>
          button.attributes("aria-label") === "Split active pane right",
      )!
      .trigger("click");
    await flushPromises();

    w.findComponent({ name: "Splitter" }).vm.$emit("resizeend", {
      originalEvent: new Event("mouseup"),
      sizes: [30, 70],
    });
    await flushPromises();

    expect(
      w
        .findAll("[data-terminal-grid-panel-size]")
        .map((panel) => panel.attributes("data-terminal-grid-panel-size")),
    ).toEqual(["30", "70"]);
    w.unmount();
  });

  it("keeps stream error details controls vertically centered", () => {
    const w = mount(StreamStatusBar, {
      props: { status: "disconnected", error: "connection closed" },
      global: {
        plugins: [[PrimeVue, { unstyled: true, pt: primeVuePassthrough }]],
      },
    });

    const details = w.get('button[aria-label="Show error details"]');
    expect(details.classes()).toContain("inline-flex");
    expect(details.classes()).toContain("items-center");
    expect(details.classes()).toContain("h-7");
    w.unmount();
  });

  it("disables split controls while a single terminal pane is recording", async () => {
    const w = mount(TerminalPanel, {
      props: {
        ...props,
        config: { maxPanes: 2 },
        recording: {
          class: "terminal",
          policy: "manual",
          authoritative: true,
        },
      },
    });
    await flushPromises();

    expect(
      w
        .get('button[aria-label="Split active pane right"]')
        .attributes("aria-disabled"),
    ).toBe("false");

    await w
      .findAll("button")
      .find((button) => button.text().includes("Record"))!
      .trigger("click");
    await flushPromises();

    expect(w.text()).toContain("REC");
    expect(
      w
        .get('button[aria-label="Split active pane right"]')
        .attributes("aria-disabled"),
    ).toBe("true");
    w.unmount();
  });

  it("does not show the split recording notice when connection recording is disabled", async () => {
    const w = mount(TerminalPanel, {
      props: {
        ...props,
        config: { maxPanes: 2 },
        recording: {
          class: "terminal",
          policy: "disabled",
          authoritative: true,
        },
      },
    });
    await flushPromises();

    await w
      .get('button[aria-label="Split active pane right"]')
      .trigger("click");
    await flushPromises();

    expect(w.findAll("[data-terminal-grid-pane]")).toHaveLength(2);
    expect(w.text()).not.toContain("Recording disabled for split view");
    expect(w.text()).not.toContain("Recording off");
    w.unmount();
  });

  it("disables terminal recording controls for multi-pane workspaces", async () => {
    const w = mount(TerminalPanel, {
      props: {
        ...props,
        config: { maxPanes: 2 },
        recording: {
          class: "terminal",
          policy: "manual",
          authoritative: true,
        },
      },
    });
    await flushPromises();

    await w
      .get('button[aria-label="Split active pane right"]')
      .trigger("click");
    await flushPromises();

    expect(w.text()).not.toContain("Recording disabled for split view");
    expect(w.text()).not.toContain("Recording off");
    expect(w.text()).not.toContain("Start recording");
    const recordButtons = w
      .findAll("button")
      .filter((button) => button.text().includes("Record"));
    expect(recordButtons).toHaveLength(1);
    expect(recordButtons[0].attributes("disabled")).toBeDefined();
    w.unmount();
  });

  it("reconnects a failed stream from the status bar", async () => {
    const w = mount(TerminalPanel, { props });
    await flushPromises();
    expect(streamSockets()).toHaveLength(1);
    streamSockets()[0].emit("error");
    await flushPromises();

    await w
      .findAll("button")
      .find((button) => button.text().includes("Reconnect"))!
      .trigger("click");
    await flushPromises();

    expect(streamSockets()).toHaveLength(2);
    expect(streamSockets()[0].closed).toBe(true);
    w.unmount();
  });

  it("stays connecting during a forced reconnect despite an old connection failure", async () => {
    const ticketResolvers: ((ticket: string) => void)[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const url = typeof input === "string" ? input : input.toString();
        if (url.includes("/tickets")) {
          const ticket = await new Promise<string>((resolve) =>
            ticketResolvers.push(resolve),
          );
          return new Response(JSON.stringify({ ticket }), {
            status: 201,
            headers: { "Content-Type": "application/json" },
          });
        }
        return new Response(JSON.stringify({}), {
          headers: { "Content-Type": "application/json" },
        });
      }),
    );
    const Host = defineComponent({
      setup() {
        const stream = useStream("c1", props.source, {});
        return { reconnect: stream.reconnect, status: stream.status };
      },
      template:
        '<button type="button" @click="reconnect">{{ status }}</button>',
    });
    const w = mount(Host, { global: { plugins: [pinia] } });
    await nextTick();
    ticketResolvers[0]("t1");
    await flushPromises();
    useConnectionStatusStore().failed("c1", "earlier dial failure");

    await w.get("button").trigger("click");
    await nextTick();
    expect(w.get("button").text()).toBe("connecting");
    ticketResolvers[1]("t2");
    await flushPromises();
    w.unmount();
  });

  it("reports the HTTP status of a refused ticket", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(
        async () =>
          new Response(JSON.stringify({ error: "forbidden" }), {
            status: 403,
            headers: { "Content-Type": "application/json" },
          }),
      ),
    );
    const Host = defineComponent({
      setup() {
        const stream = useStream("c1", props.source, {});
        return { status: stream.status, failure: stream.failureStatus };
      },
      template: "<p>{{ status }} {{ failure }}</p>",
    });
    const w = mount(Host, { global: { plugins: [pinia] } });
    await flushPromises();
    expect(w.get("p").text()).toBe("error 403");
    w.unmount();
  });

  it("opens no socket when unmounted before its ticket arrives", async () => {
    const ticketResolvers: ((ticket: string) => void)[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const url = typeof input === "string" ? input : input.toString();
        if (url.includes("/tickets")) {
          const ticket = await new Promise<string>((resolve) =>
            ticketResolvers.push(resolve),
          );
          return new Response(JSON.stringify({ ticket }), {
            status: 201,
            headers: { "Content-Type": "application/json" },
          });
        }
        return new Response(JSON.stringify({}), {
          headers: { "Content-Type": "application/json" },
        });
      }),
    );
    const Host = defineComponent({
      setup() {
        const stream = useStream("c1", props.source, {});
        return { status: stream.status };
      },
      template: "<p>{{ status }}</p>",
    });
    const w = mount(Host, { global: { plugins: [pinia] } });
    await nextTick();
    expect(ticketResolvers).toHaveLength(1);
    w.unmount();

    ticketResolvers[0]("late");
    await flushPromises();
    expect(streamSockets()).toHaveLength(0);
  });

  it("ignores a stale pending ticket when reconnect is forced", async () => {
    const ticketResolvers: ((ticket: string) => void)[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const url = typeof input === "string" ? input : input.toString();
        if (url.includes("/tickets")) {
          const ticket = await new Promise<string>((resolve) =>
            ticketResolvers.push(resolve),
          );
          return new Response(JSON.stringify({ ticket }), {
            status: 201,
            headers: { "Content-Type": "application/json" },
          });
        }
        return new Response(JSON.stringify({}), {
          headers: { "Content-Type": "application/json" },
        });
      }),
    );
    const Host = defineComponent({
      setup() {
        const stream = useStream("c1", props.source, {});
        return { reconnect: stream.reconnect };
      },
      template: '<button type="button" @click="reconnect">Reconnect</button>',
    });
    const w = mount(Host, { global: { plugins: [pinia] } });
    await nextTick();
    expect(ticketResolvers).toHaveLength(1);

    await w.get("button").trigger("click");
    expect(ticketResolvers).toHaveLength(2);

    ticketResolvers[0]("stale");
    await flushPromises();
    expect(streamSockets()).toHaveLength(0);

    ticketResolvers[1]("fresh");
    await flushPromises();
    expect(streamSockets()).toHaveLength(1);
    expect(streamSockets()[0].url).toContain("ticket=fresh");
    w.unmount();
  });

  it("keeps log streams scrolled to bottom after KeepAlive reactivation", async () => {
    const original = Object.getOwnPropertyDescriptor(
      HTMLElement.prototype,
      "scrollHeight",
    );
    Object.defineProperty(HTMLElement.prototype, "scrollHeight", {
      configurable: true,
      get: () => 500,
    });
    const Host = defineComponent({
      components: { LogStreamPanel },
      setup() {
        const show = ref(true);
        return { show, props };
      },
      template:
        '<KeepAlive><LogStreamPanel v-if="show" v-bind="props" /></KeepAlive>',
    });
    const w = mount(Host);
    await flushPromises();

    FakeWS.instances[0].emit("message", { data: "first line" });
    await flushPromises();
    let viewport = w.get('[data-test="log-viewport"]').element as HTMLElement;
    expect(viewport.scrollTop).toBe(500);

    viewport.scrollTop = 0;
    (w.vm as unknown as { show: boolean }).show = false;
    await flushPromises();
    (w.vm as unknown as { show: boolean }).show = true;
    await flushPromises();

    viewport = w.get('[data-test="log-viewport"]').element as HTMLElement;
    expect(viewport.scrollTop).toBe(500);

    if (original) {
      Object.defineProperty(HTMLElement.prototype, "scrollHeight", original);
    } else {
      delete (HTMLElement.prototype as { scrollHeight?: number }).scrollHeight;
    }
    w.unmount();
  });

  it("does not force log scroll on reactivation when following is off", async () => {
    const original = Object.getOwnPropertyDescriptor(
      HTMLElement.prototype,
      "scrollHeight",
    );
    Object.defineProperty(HTMLElement.prototype, "scrollHeight", {
      configurable: true,
      get: () => 500,
    });
    const Host = defineComponent({
      components: { LogStreamPanel },
      setup() {
        const show = ref(true);
        return { show, props };
      },
      template:
        '<KeepAlive><LogStreamPanel v-if="show" v-bind="props" /></KeepAlive>',
    });
    const w = mount(Host);
    await flushPromises();
    FakeWS.instances[0].emit("message", { data: "first line" });
    await flushPromises();

    await w
      .findAll("button")
      .find((button) => button.text().includes("Following"))!
      .trigger("click");
    const viewport = w.get('[data-test="log-viewport"]').element as HTMLElement;
    viewport.scrollTop = 0;

    (w.vm as unknown as { show: boolean }).show = false;
    await flushPromises();
    (w.vm as unknown as { show: boolean }).show = true;
    await flushPromises();

    expect(
      (w.get('[data-test="log-viewport"]').element as HTMLElement).scrollTop,
    ).toBe(0);

    if (original) {
      Object.defineProperty(HTMLElement.prototype, "scrollHeight", original);
    } else {
      delete (HTMLElement.prototype as { scrollHeight?: number }).scrollHeight;
    }
    w.unmount();
  });

  it("disposes a terminal whose mount throws and offers Retry", async () => {
    mockTerminal.failOpen = true;
    const w = mount(TerminalPanel, { props });
    await flushPromises();
    expect(w.text()).toContain("The terminal failed to load.");
    expect(mockTerminal.disposed).toBe(1);
    w.unmount();
  });

  it("does not create a terminal when unmounted while the engine loads", async () => {
    const w = mount(TerminalPanel, { props });
    w.unmount();
    await flushPromises();
    expect(mockTerminal.options).toHaveLength(0);
  });

  it("drops frames that arrive after the panel unmounts", async () => {
    const w = mount(TerminalPanel, { props });
    await flushPromises();
    const socket = streamSockets()[0];
    socket.emit("open");
    socket.emit("message", { data: "before" });
    w.unmount();
    socket.emit("message", { data: "after" });
    expect(mockTerminal.writes).toContain("before");
    expect(mockTerminal.writes).not.toContain("after");
  });

  it("offers Reconnect when the channel is closed under a mounted panel", async () => {
    const w = mount(TerminalPanel, { props });
    await flushPromises();
    streamSockets()[0].emit("open");
    await flushPromises();
    useStreamChannelsStore().closeForConnection("c1");
    await flushPromises();
    const status = w.get('[data-test="terminal-status"]');
    expect(status.text()).toBe("Disconnected");
    // The card carries the state and Reconnect; the header keeps only its dot.
    expect(status.classes()).toContain("sr-only");
    expect(
      w.get('[data-test="terminal-status-dot"]').attributes("aria-label"),
    ).toBe("Disconnected");
    expect(
      w
        .findAll('button[aria-label="Reconnect"]')
        .filter(
          (b) => !b.element.closest('[data-test="terminal-connection-notice"]'),
        ),
    ).toHaveLength(0);
    await w
      .get('[data-test="terminal-connection-notice"] button')
      .trigger("click");
    await flushPromises();
    expect(streamSockets()).toHaveLength(2);
    w.unmount();
  });

  it("copies on select only what the mouse selected, never a Find hit", async () => {
    const writeText = vi.fn(async () => {});
    vi.stubGlobal("isSecureContext", true);
    vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText } });
    const prefs = useTerminalPreferences();
    prefs.update({ copyOnSelect: true });
    mockTerminal.selection = "";
    mockTerminal.selectionHandlers = [];
    try {
      const w = mount(TerminalPanel, {
        props: { ...props, config: { search: true } },
      });
      await flushPromises();

      mockTerminal.selection = "find hit";
      for (const fn of mockTerminal.selectionHandlers) fn();
      await flushPromises();
      expect(writeText).not.toHaveBeenCalled();

      const host = w.get(".xterm-host").element;
      const text = host.querySelector(".xterm-screen")!;
      text.dispatchEvent(new MouseEvent("mousedown", { bubbles: true }));
      mockTerminal.selection = "picked";
      for (const fn of mockTerminal.selectionHandlers) fn();
      window.dispatchEvent(new MouseEvent("mouseup", { bubbles: true }));
      await flushPromises();
      expect(writeText).toHaveBeenCalledTimes(1);
      expect(writeText).toHaveBeenCalledWith("picked");

      text.dispatchEvent(new MouseEvent("mousedown", { bubbles: true }));
      mockTerminal.selection = "";
      window.dispatchEvent(new MouseEvent("mouseup", { bubbles: true }));
      await flushPromises();
      expect(writeText).toHaveBeenCalledTimes(1);

      mockTerminal.selection = "find hit";
      host
        .querySelector(".scrollbar")!
        .dispatchEvent(new MouseEvent("mousedown", { bubbles: true }));
      window.dispatchEvent(new MouseEvent("mouseup", { bubbles: true }));
      await flushPromises();
      expect(writeText).toHaveBeenCalledTimes(1);
      w.unmount();
    } finally {
      mockTerminal.selection = "";
      prefs.reset();
      vi.unstubAllGlobals();
    }
  });

  it("names the scrollback choice and states its memory cost", async () => {
    const w = mount(TerminalPanel, { props, attachTo: document.body });
    await flushPromises();
    await w.get('button[aria-label="Terminal settings"]').trigger("click");
    await flushPromises();
    const combo = document.querySelector<HTMLElement>(
      '[role="combobox"][aria-describedby]',
    )!;
    const name = combo
      .getAttribute("aria-labelledby")
      ?.split(" ")
      .map((id) => document.getElementById(id)?.textContent?.trim())
      .join(" ");
    expect(name).toBe("Scrollback");
    const hint = document.getElementById(
      combo.getAttribute("aria-describedby")!,
    );
    expect(hint?.textContent).toMatch(
      /^\s*About \d+ MB per terminal at 80 columns/,
    );
    w.unmount();
  });

  it("saves the terminal output as a text file", async () => {
    const blobs: Blob[] = [];
    const names: string[] = [];
    vi.stubGlobal("URL", {
      ...URL,
      createObjectURL: (blob: Blob) => {
        blobs.push(blob);
        return "blob:transcript";
      },
      revokeObjectURL: () => {},
    });
    const click = vi
      .spyOn(HTMLAnchorElement.prototype, "click")
      .mockImplementation(function (this: HTMLAnchorElement) {
        names.push(this.download);
      });
    try {
      const w = mount(TerminalPanel, { props });
      await flushPromises();
      await w.get('button[aria-label="Save output"]').trigger("click");
      expect(blobs).toHaveLength(0);

      mockTerminal.rows = ["$ uptime", " up 3 days", "", ""];
      await w.get('button[aria-label="Save output"]').trigger("click");
      expect(names).toEqual([expect.stringMatching(/^terminal-.*\.txt$/)]);
      expect(await blobs[0].text()).toBe("$ uptime\n up 3 days\n");
      w.unmount();
    } finally {
      click.mockRestore();
      vi.unstubAllGlobals();
    }
  });

  it("keeps the browser's own context menu and hides Paste on plain-HTTP pages", async () => {
    vi.stubGlobal("isSecureContext", false);
    try {
      const w = mount(TerminalPanel, { props });
      await flushPromises();
      const menu = new MouseEvent("contextmenu", {
        bubbles: true,
        cancelable: true,
      });
      w.get(".xterm-host").element.dispatchEvent(menu);
      expect(menu.defaultPrevented).toBe(false);
      expect(w.find('[aria-label="Paste"]').exists()).toBe(false);
      w.unmount();
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it("replaces the context menu with terminal actions on secure pages", async () => {
    vi.stubGlobal("isSecureContext", true);
    try {
      const w = mount(TerminalPanel, { props });
      await flushPromises();
      const menu = new MouseEvent("contextmenu", {
        bubbles: true,
        cancelable: true,
      });
      w.get(".xterm-host").element.dispatchEvent(menu);
      expect(menu.defaultPrevented).toBe(true);
      w.unmount();
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it("keeps one polite live region and points screen reader users at the setting", async () => {
    const w = mount(TerminalPanel, { props });
    await flushPromises();
    streamSockets()[0].emit("open");
    await flushPromises();
    useStreamChannelsStore().closeForConnection("c1");
    await flushPromises();
    expect(w.find('[data-test="terminal-connection-notice"]').exists()).toBe(
      true,
    );
    expect(
      w.findAll(
        '[aria-live="polite"], [role="alert"], [role="status"]:not([aria-live="assertive"])',
      ),
    ).toHaveLength(1);

    const host = w.get('[role="application"]');
    const hint = w.get(`#${host.attributes("aria-describedby")}`);
    expect(hint.text()).toContain("Terminal settings");
    w.unmount();
  });

  it("describes xterm's focused textarea with the screen reader hint", async () => {
    const prefs = useTerminalPreferences();
    const w = mount(TerminalPanel, { props, attachTo: document.body });
    await flushPromises();
    const input = w.get("textarea");
    const hintId = input.attributes("aria-describedby");
    expect(hintId).toBeTruthy();
    expect(w.get(`#${hintId}`).text()).toContain("Terminal settings");

    prefs.toggle("screenReaderMode");
    await flushPromises();
    expect(input.attributes("aria-describedby")).toBeUndefined();
    prefs.toggle("screenReaderMode");
    w.unmount();
  });

  it("leaves Ctrl+F to the shell and opens search on Ctrl+Shift+F", async () => {
    const w = mount(TerminalPanel, {
      props: { ...props, config: { search: true } },
    });
    await flushPromises();
    const handler = mockTerminal.keyHandlers.at(-1)!;
    const key = (init: KeyboardEventInit) =>
      new KeyboardEvent("keydown", { code: "KeyF", key: "f", ...init });

    expect(handler(key({ ctrlKey: true }))).toBe(true);
    await flushPromises();
    expect(w.find('[aria-label="Find in terminal"]').exists()).toBe(false);

    expect(handler(key({ ctrlKey: true, shiftKey: true }))).toBe(false);
    await flushPromises();
    expect(w.find('[aria-label="Find in terminal"]').exists()).toBe(true);
    w.unmount();
  });

  it("moves keyboard focus out of the terminal to its toolbar on Ctrl+Shift+L", async () => {
    const w = mount(TerminalPanel, {
      props: { ...props, config: { search: true } },
      attachTo: document.body,
    });
    await flushPromises();
    const handler = mockTerminal.keyHandlers.at(-1)!;
    const consumed = !handler(
      new KeyboardEvent("keydown", {
        code: "KeyL",
        key: "L",
        ctrlKey: true,
        shiftKey: true,
      }),
    );
    await flushPromises();
    expect(consumed).toBe(true);
    const toolbar = w.get('[role="toolbar"][aria-label="Shell 1 controls"]');
    expect(toolbar.element.contains(document.activeElement)).toBe(true);
    const focused = document.activeElement as HTMLElement;
    expect(focused.tagName).toBe("BUTTON");
    expect(focused.classList.contains("ring-2")).toBe(true);
    focused.blur();
    expect(focused.classList.contains("ring-2")).toBe(false);
    w.unmount();
  });

  it("names the panes hidden behind a maximized one and restores them in one click", async () => {
    const w = mount(TerminalPanel, {
      props: { ...props, config: { maxPanes: 3 } },
      attachTo: document.body,
    });
    await flushPromises();
    const splitRight = w.get('button[aria-label="Split active pane right"]');
    await splitRight.trigger("click");
    await splitRight.trigger("click");
    await flushPromises();
    expect(w.find('[data-test="terminal-hidden-panes"]').exists()).toBe(false);

    await w
      .findAll('button[aria-label="Maximize pane"]')
      .at(-1)!
      .trigger("click");
    await flushPromises();
    const chip = w.get('[data-test="terminal-hidden-panes"]');
    expect(chip.text()).toContain("+2 hidden panes");

    await chip.trigger("click");
    await flushPromises();
    expect(w.find('[data-test="terminal-hidden-panes"]').exists()).toBe(false);
    expect(w.findAll("[data-terminal-grid-pane]")).toHaveLength(3);
    w.unmount();
  });

  it("shows zoom and search controls only when the manifest enables them", async () => {
    const plain = mount(TerminalPanel, { props });
    await flushPromises();
    expect(plain.find('[aria-label="Search terminal"]').exists()).toBe(false);
    expect(plain.find('[aria-label="Zoom in"]').exists()).toBe(false);
    plain.unmount();

    const w = mount(TerminalPanel, {
      props: { ...props, config: { zoom: true, search: true } },
    });
    await flushPromises();
    expect(w.find('[aria-label="Zoom in"]').exists()).toBe(true);
    expect(w.find('[aria-label="Search terminal"]').exists()).toBe(true);

    await w.find('[aria-label="Search terminal"]').trigger("click");
    await flushPromises();
    expect(w.find('[aria-label="Find in terminal"]').exists()).toBe(true);
    w.unmount();
  });

  it("runs terminal search through the xterm search addon", async () => {
    const w = mount(TerminalPanel, {
      props: { ...props, config: { search: true } },
    });
    await flushPromises();
    expect(mockTerminal.options.at(-1)).toMatchObject({
      allowProposedApi: true,
    });

    await w.find('[aria-label="Search terminal"]').trigger("click");
    await flushPromises();
    await w.get('[aria-label="Find in terminal"]').setValue("nginx");

    const search = mockSearch.instances.at(-1)!;
    expect(search.findNext).toHaveBeenCalledWith(
      "nginx",
      expect.objectContaining({ incremental: true }),
    );

    await w.find('[aria-label="Previous match"]').trigger("click");
    expect(search.findPrevious).toHaveBeenCalledWith(
      "nginx",
      expect.objectContaining({ incremental: false }),
    );
    w.unmount();
  });

  it("loads terminal search when manifest config arrives after mount", async () => {
    const w = mount(TerminalPanel, {
      props: { ...props, config: {} },
    });
    await flushPromises();
    expect(mockSearch.instances).toHaveLength(0);

    await w.setProps({ config: { search: true } });
    await flushPromises();
    expect(mockSearch.instances).toHaveLength(1);

    await w.find('[aria-label="Search terminal"]').trigger("click");
    await flushPromises();
    await w.get('[aria-label="Find in terminal"]').setValue("docker");

    expect(mockSearch.instances[0].findNext).toHaveBeenCalledWith(
      "docker",
      expect.objectContaining({ incremental: true }),
    );
    w.unmount();
  });

  it("shows an opening notice only when the first connect is slow", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    try {
      const w = mount(TerminalPanel, { props });
      await flushPromises();
      const notice = () => w.find('[data-test="terminal-opening"]');
      vi.advanceTimersByTime(300);
      await nextTick();
      expect(notice().exists()).toBe(false);

      vi.advanceTimersByTime(300);
      await nextTick();
      expect(notice().text()).toContain("Opening session");

      streamSockets()[0].emit("open");
      await flushPromises();
      await vi.waitFor(() => expect(notice().exists()).toBe(false));
      w.unmount();
    } finally {
      vi.useRealTimers();
    }
  });

  it("measures emoji and CJK with Unicode 11 widths", async () => {
    const w = mount(TerminalPanel, { props });
    await flushPromises();
    const terminal = mockTerminal.instances.at(-1)!;
    const { Unicode11Addon } = await import("@xterm/addon-unicode11");
    expect(terminal.addons.some((a) => a instanceof Unicode11Addon)).toBe(true);
    expect(terminal.unicode.activeVersion).toBe("11");
    w.unmount();
  });

  it("applies cursor and scrollback preferences to open terminals", async () => {
    const prefs = useTerminalPreferences();
    const w = mount(TerminalPanel, { props });
    await flushPromises();
    const options = mockTerminal.options.at(-1)!;
    expect(options).toMatchObject({
      cursorStyle: "block",
      cursorBlink: true,
      scrollback: 10_000,
    });

    prefs.update({
      cursorStyle: "bar",
      cursorBlink: false,
      scrollback: 50_000,
    });
    await flushPromises();
    expect(options).toMatchObject({
      cursorStyle: "bar",
      cursorBlink: false,
      scrollback: 50_000,
    });
    prefs.reset();
    w.unmount();
  });

  it("searches by whole word or regex and flags an invalid pattern", async () => {
    const w = mount(TerminalPanel, {
      props: { ...props, config: { search: true } },
    });
    await flushPromises();
    await w.find('[aria-label="Search terminal"]').trigger("click");
    await flushPromises();
    const search = mockSearch.instances[0];

    await w.get('button[aria-label="Match whole word"]').trigger("click");
    await w.get('[aria-label="Find in terminal"]').setValue("err");
    expect(search.findNext).toHaveBeenLastCalledWith(
      "err",
      expect.objectContaining({ wholeWord: true, regex: false }),
    );
    expect(
      w.get('button[aria-label="Match whole word"]').attributes("aria-pressed"),
    ).toBe("true");

    await w.get('button[aria-label="Use regular expression"]').trigger("click");
    const cleared = mockTerminal.clearedSelections;
    await w.get('[aria-label="Find in terminal"]').setValue("err(or");
    expect(mockTerminal.clearedSelections).toBeGreaterThan(cleared);
    expect(search.findNext).not.toHaveBeenCalledWith(
      "err(or",
      expect.anything(),
    );
    expect(w.get('[data-test="terminal-search-count"]').text()).toBe(
      "Invalid pattern",
    );
    expect(
      w.get('[aria-label="Find in terminal"]').attributes("aria-invalid"),
    ).toBe("true");

    await w.get('[aria-label="Find in terminal"]').setValue("err(or)?");
    await vi.waitFor(() =>
      expect(search.findNext).toHaveBeenLastCalledWith(
        "err(or)?",
        expect.objectContaining({ wholeWord: true, regex: true }),
      ),
    );
    w.unmount();
  });

  it("uses CodeMirror instead of the textarea fallback when the loader succeeds", async () => {
    const w = mount(QueryEditorPanel, { props });
    await flushPromises();

    expect(w.find(".shellcn-codemirror-host").exists()).toBe(true);
    expect(w.find("textarea.resize-none").exists()).toBe(false);
    w.unmount();
  });

  it("offers keyboard users a skip past the editor to the results", async () => {
    const w = mount(QueryEditorPanel, { props, attachTo: document.body });
    await flushPromises();

    const skip = w.get('[data-test="skip-to-results"]');
    expect(skip.text()).toBe("Skip to results");
    await skip.trigger("click");
    const results = w.get('[role="region"][aria-label$="results"]');
    expect(document.activeElement).toBe(results.element);
    w.unmount();
  });

  it("shows a skeleton while the query editor engine is loading", async () => {
    const w = mount(QueryEditorPanel, { props });
    expect(w.find('[data-test="skeleton-list"]').exists()).toBe(true);

    await flushPromises();

    expect(w.find('[data-test="skeleton-list"]').exists()).toBe(false);
    expect(w.find(".shellcn-codemirror-host").isVisible()).toBe(true);
    w.unmount();
  });

  it("shows a loader while the terminal engine is loading", async () => {
    const w = mount(TerminalPanel, { props });
    expect(w.find('[data-test="panel-loader"]').exists()).toBe(true);

    await flushPromises();

    expect(w.find('[data-test="panel-loader"]').exists()).toBe(false);
    w.unmount();
  });

  it("keeps recording controls in the terminal workspace bar", async () => {
    const w = mount(TerminalPanel, {
      props: {
        ...props,
        recording: {
          class: "terminal",
          policy: "manual",
          authoritative: true,
        },
      },
    });
    await flushPromises();

    expect(w.find(".border-b").text()).toContain("Record");
    expect(
      w.findAll("button").filter((b) => b.text().includes("Record")),
    ).toHaveLength(1);
    w.unmount();
  });

  it("shows a loader while the remote desktop engine is connecting", () => {
    const w = mount(RemoteDesktopPanel, {
      props,
      global: { plugins: [pinia] },
    });
    expect(w.find('[data-test="panel-loader"]').exists()).toBe(true);
    expect(w.text()).not.toContain(
      "Remote desktop session is waiting for a stream route.",
    );
    w.unmount();
  });

  it("disconnects a remote desktop session when the connection is cleaned up", async () => {
    const w = mount(RemoteDesktopPanel, {
      props,
      global: { plugins: [pinia] },
    });
    await flushPromises();

    const active = mockNoVnc.instances.at(-1);
    expect(active).toBeTruthy();
    cleanupConnection("c1");

    expect(active?.disconnectCalls).toBe(1);
    w.unmount();
  });

  it("shows a skeleton while a code editor document is loading", async () => {
    let resolveFetch: () => void = () => {};
    vi.stubGlobal("ResizeObserver", FakeResizeObserver);
    vi.stubGlobal(
      "fetch",
      vi.fn(
        () =>
          new Promise<Response>((resolve) => {
            resolveFetch = () =>
              resolve(
                new Response(JSON.stringify("apiVersion: v1\nkind: Pod\n"), {
                  status: 200,
                  headers: { "Content-Type": "application/json" },
                }),
              );
          }),
      ),
    );

    const w = mount(CodeEditorPanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "kubernetes.resource.yaml" },
        config: { language: "yaml" },
      },
    });
    await flushPromises();
    expect(w.find('[data-test="skeleton-list"]').exists()).toBe(true);

    resolveFetch();
    await flushPromises();
    await flushPromises();
    expect(w.find('[data-test="skeleton-list"]').exists()).toBe(false);
    expect(w.find(".shellcn-codemirror-host").exists()).toBe(true);
    w.unmount();
  });

  it("ignores stale code editor document loads after the source changes", async () => {
    let resolveFirst: () => void = () => {};
    let resolveSecond: () => void = () => {};
    vi.stubGlobal("ResizeObserver", FakeResizeObserver);
    vi.stubGlobal(
      "fetch",
      vi.fn(
        (url: string) =>
          new Promise<Response>((resolve) => {
            const respond = (content: string) =>
              resolve(
                new Response(JSON.stringify(content), {
                  status: 200,
                  headers: { "Content-Type": "application/json" },
                }),
              );
            if (url.includes("kubernetes.resource.first")) {
              resolveFirst = () => respond("first document");
              return;
            }
            resolveSecond = () => respond("second document");
          }),
      ),
    );

    const w = mount(CodeEditorPanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "kubernetes.resource.first" },
        config: { language: "yaml" },
      },
    });
    await flushPromises();

    await w.setProps({
      source: { routeId: "kubernetes.resource.second" },
    });
    await flushPromises();

    resolveSecond();
    await flushPromises();
    await flushPromises();
    expect(mockCodeMirror.createdValues).toEqual(["second document"]);

    resolveFirst();
    await flushPromises();
    await flushPromises();
    expect(mockCodeMirror.createdValues).toEqual(["second document"]);
    w.unmount();
  });

  it("saves initial code editor content under a configured JSON body key", async () => {
    const calls: { url: string; method?: string; body: unknown }[] = [];
    vi.unstubAllGlobals();
    vi.stubGlobal("ResizeObserver", FakeResizeObserver);
    installFetch((url, init) => {
      calls.push({
        url,
        method: init?.method,
        body: init?.body ? JSON.parse(init.body as string) : undefined,
      });
      return { body: { ok: true } };
    });
    mockCodeMirror.value = '{"id":"ada","name":"Ada"}';

    const w = mount(CodeEditorPanel, {
      props: {
        connectionId: "c1",
        config: {
          language: "json",
          initialContent: '{\n  "id": "example"\n}',
          saveRouteId: "search.document.upsert",
          saveMethod: "POST",
          saveParams: { index: "people" },
          saveBodyKey: "document",
          saveExtra: { action: "upsert" },
        },
      },
    });
    await flushPromises();

    await w
      .findAll("button")
      .find((button) => button.text().includes("Save"))!
      .trigger("click");
    await flushPromises();

    expect(calls).toEqual([
      {
        url: expect.stringContaining("search.document.upsert"),
        method: "POST",
        body: {
          action: "upsert",
          document: { id: "ada", name: "Ada" },
        },
      },
    ]);
    w.unmount();
  });

  it("opens read-only when the session blocks the save route", async () => {
    vi.unstubAllGlobals();
    vi.stubGlobal("ResizeObserver", FakeResizeObserver);
    installFetch(() => ({ body: "select 1" }));
    useConnectionStatusStore().applySession("c1", {
      state: ConnectionSessionState.Connected,
      blockedRoutes: { "db.view.replace": "This connection is read-only." },
    } as never);
    const w = mount(CodeEditorPanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "db.view.source" },
        config: {
          language: "sql",
          saveRouteId: "db.view.replace",
          saveMethod: "PUT",
        },
      },
    });
    await flushPromises();
    expect(w.findAll("button").some((b) => b.text().includes("Save"))).toBe(
      false,
    );
    w.unmount();
  });

  it("shows a refused save in full as a dismissible alert that clears on the next edit", async () => {
    vi.unstubAllGlobals();
    vi.stubGlobal("ResizeObserver", FakeResizeObserver);
    const reason =
      "the statement changes another function than the one opened (a new name or argument list creates a new function); edit this function's body or options, or create the new one from the SQL tab";
    installFetch((_url, init) => {
      if (init?.method === "PUT")
        return { status: 400, body: { error: reason } };
      return { body: "select 1" };
    });
    mockCodeMirror.value = "select 1";
    const w = mount(CodeEditorPanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "db.function.source" },
        config: {
          language: "sql",
          saveRouteId: "db.function.replace",
          saveMethod: "PUT",
        },
      },
    });
    await flushPromises();
    const save = () =>
      w
        .findAll("button")
        .find((b) => b.text().includes("Save"))!
        .trigger("click");
    mockCodeMirror.onChange?.("select 2");
    await flushPromises();
    await save();
    await flushPromises();

    const alert = w.find('[data-test="save-error"] [role="alert"]');
    expect(alert.exists()).toBe(true);
    expect(alert.text()).toContain(
      "The statement changes another function than the one opened" +
        reason.slice(
          "the statement changes another function than the one opened".length,
        ),
    );
    expect(alert.classes().join(" ")).not.toContain("truncate");
    expect(alert.find(".truncate").exists()).toBe(false);

    mockCodeMirror.onChange?.("select 3");
    await flushPromises();
    expect(w.find('[data-test="save-error"]').exists()).toBe(false);

    await save();
    await flushPromises();
    await w
      .find('[data-test="save-error"] [data-pc-section="closebutton"]')
      .trigger("click");
    await flushPromises();
    expect(w.find('[data-test="save-error"]').exists()).toBe(false);
    w.unmount();
  });

  it("keeps the saved state when the save answers with the server's canonical text", async () => {
    vi.unstubAllGlobals();
    vi.stubGlobal("ResizeObserver", FakeResizeObserver);
    installFetch((_url, init) => {
      if (init?.method === "PUT")
        return { body: { ok: true, content: "SELECT id\n  FROM t;" } };
      return { body: "select id from t" };
    });
    mockCodeMirror.value = "select id from t";
    mockCodeMirror.echoSetValue = true;
    const w = mount(CodeEditorPanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "db.view.source" },
        config: {
          language: "sql",
          saveRouteId: "db.view.replace",
          saveMethod: "PUT",
          refreshField: "content",
          originalKey: "original",
          saveToast: { summary: "Definition saved" },
        },
      },
    });
    await flushPromises();
    mockCodeMirror.onChange?.("select id from t where 1 = 1");
    await flushPromises();
    await w
      .findAll("button")
      .find((b) => b.text().includes("Save"))!
      .trigger("click");
    await flushPromises();

    expect(w.text()).toContain("Definition saved");
    mockCodeMirror.echoSetValue = false;
    w.unmount();
  });

  it("offers reload, compare and overwrite when a save conflicts", async () => {
    const posts: unknown[] = [];
    vi.unstubAllGlobals();
    vi.stubGlobal("ResizeObserver", FakeResizeObserver);
    let server = "name: theirs\n";
    installFetch((_url, init) => {
      if (init?.method === "POST") {
        const body = JSON.parse(init.body as string);
        posts.push(body);
        if (!body.force) {
          return { status: 409, body: { error: "conflict: changed" } };
        }
        return { body: { ok: true, content: body.content } };
      }
      return { body: server };
    });
    mockCodeMirror.value = "name: mine\n";
    const w = mount(CodeEditorPanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "kubernetes.resource.yaml" },
        config: {
          language: "yaml",
          saveRouteId: "kubernetes.resource.apply",
          saveMethod: "POST",
          refreshField: "content",
          originalKey: "original",
        },
      },
    });
    await flushPromises();
    mockCodeMirror.onChange?.("name: mine\n");
    await flushPromises();
    server = "name: theirs-v2\n";
    const button = (label: string) =>
      w.findAll("button").find((b) => b.text().includes(label))!;
    await button("Save").trigger("click");
    await flushPromises();

    const banner = w.find('[data-test="save-conflict"]');
    expect(banner.exists()).toBe(true);
    expect(banner.text()).toContain("changed on the server");

    await button("Compare").trigger("click");
    await flushPromises();
    expect(JSON.stringify(mockCodeMirror.diffOptions)).toContain("theirs-v2");

    await button("Overwrite").trigger("click");
    await flushPromises();
    expect(posts).toEqual([
      { content: "name: mine\n", original: "name: theirs\n" },
      { content: "name: mine\n", original: "name: theirs\n", force: true },
    ]);
    expect(w.find('[data-test="save-conflict"]').exists()).toBe(false);
    w.unmount();
  });

  it("re-reads the document after a save when its watch reports synced mid-save", async () => {
    vi.unstubAllGlobals();
    vi.stubGlobal("ResizeObserver", FakeResizeObserver);
    vi.stubGlobal("WebSocket", FakeWS);
    FakeWS.instances = [];
    let reads = 0;
    let release: (() => void) | undefined;
    const json = (body: unknown, status = 200) =>
      new Response(JSON.stringify(body), {
        status,
        headers: { "Content-Type": "application/json" },
      });
    vi.stubGlobal(
      "fetch",
      async (input: RequestInfo | URL, init?: RequestInit) => {
        if (String(input).includes("/tickets"))
          return json({ ticket: "t1" }, 201);
        if (init?.method === "POST") {
          await new Promise<void>((r) => (release = r));
          return json({ ok: true });
        }
        reads += 1;
        return json("name: theirs\n");
      },
    );
    mockCodeMirror.value = "name: theirs\n";
    const w = mount(CodeEditorPanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "kubernetes.resource.yaml" },
        config: {
          language: "yaml",
          saveRouteId: "kubernetes.resource.apply",
          saveMethod: "POST",
          watch: { routeId: "kubernetes.resource.yaml.watch", synced: true },
        },
      },
    });
    await flushPromises();
    expect(reads).toBe(1);
    mockCodeMirror.onChange?.("name: mine\n");
    await flushPromises();
    await w
      .findAll("button")
      .find((b) => b.text().includes("Save"))!
      .trigger("click");
    await flushPromises();
    expect(release).toBeDefined();

    FakeWS.instances[0].emit("message", {
      data: JSON.stringify({ type: "synced" }),
    });
    await flushPromises();
    expect(reads).toBe(1);

    release!();
    await flushPromises();
    await vi.waitFor(() => expect(reads).toBe(2));
    w.unmount();
  });

  it("asks before Reload in the conflict bar discards edits", async () => {
    vi.unstubAllGlobals();
    vi.stubGlobal("ResizeObserver", FakeResizeObserver);
    let loads = 0;
    installFetch((_url, init) => {
      if (init?.method === "POST") {
        return { status: 409, body: { error: "conflict: changed" } };
      }
      loads += 1;
      return { body: "name: theirs\n" };
    });
    mockCodeMirror.value = "name: mine\n";
    const w = mount(CodeEditorPanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "kubernetes.resource.yaml" },
        config: {
          language: "yaml",
          saveRouteId: "kubernetes.resource.apply",
          saveMethod: "POST",
          originalKey: "original",
        },
      },
    });
    await flushPromises();
    mockCodeMirror.onChange?.("name: mine\n");
    await flushPromises();
    const button = (label: string) =>
      w.findAll("button").find((b) => b.text().includes(label))!;
    await button("Save").trigger("click");
    await flushPromises();
    const confirmService = (
      w.vm as unknown as {
        $confirm: { require: (options: { reject?: () => void }) => void };
      }
    ).$confirm;
    const prompt = vi
      .spyOn(confirmService, "require")
      .mockImplementation((options) => options.reject?.());

    await button("Reload").trigger("click");
    await flushPromises();

    expect(prompt).toHaveBeenCalledOnce();
    expect(loads).toBe(1);
    expect(w.find('[data-test="save-conflict"]').exists()).toBe(true);
    prompt.mockRestore();
    w.unmount();
  });

  it("keeps unsaved edits when the same resource's row refreshes", async () => {
    vi.unstubAllGlobals();
    vi.stubGlobal("ResizeObserver", FakeResizeObserver);
    let loads = 0;
    installFetch(() => {
      loads += 1;
      return { body: "name: app\n" };
    });
    const resource = { uid: "secret/db", kind: "Secret", name: "db" };
    const w = mount(CodeEditorPanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "kubernetes.resource.yaml" },
        resource,
        record: { name: "db", resourceVersion: "1" },
        config: { language: "yaml", saveRouteId: "kubernetes.resource.apply" },
      },
    });
    await flushPromises();
    mockCodeMirror.onChange?.("name: edited\n");
    await flushPromises();
    const confirmService = (
      w.vm as unknown as { $confirm: { require: (options: unknown) => void } }
    ).$confirm;
    const prompt = vi.spyOn(confirmService, "require");

    await w.setProps({
      resource: { ...resource },
      record: { name: "db", resourceVersion: "2" },
    });
    await flushPromises();

    expect(prompt).not.toHaveBeenCalled();
    expect(loads).toBe(1);
    prompt.mockRestore();
    w.unmount();
  });

  it("emits close after a successful save when saveDismiss is set", async () => {
    vi.unstubAllGlobals();
    vi.stubGlobal("ResizeObserver", FakeResizeObserver);
    installFetch(() => ({ body: { ok: true } }));
    mockCodeMirror.value = "name: app";

    const w = mount(CodeEditorPanel, {
      props: {
        connectionId: "c1",
        config: {
          language: "yaml",
          saveRouteId: "kubernetes.resource.apply",
          saveMethod: "POST",
          saveToast: { summary: "Applied" },
          saveDismiss: "close",
        },
      },
    });
    await flushPromises();

    await w
      .findAll("button")
      .find((button) => button.text().includes("Save"))!
      .trigger("click");
    await flushPromises();

    expect(w.emitted("close")).toBeTruthy();
    w.unmount();
  });

  it("review prefers the server dry-run preview when configured", async () => {
    vi.stubGlobal("ResizeObserver", FakeResizeObserver);
    vi.stubGlobal(
      "fetch",
      vi.fn(() =>
        Promise.resolve(
          new Response(
            JSON.stringify({
              ok: true,
              content: "apiVersion: v1\nkind: Pod\nstatus: {}\n",
            }),
            { status: 200, headers: { "Content-Type": "application/json" } },
          ),
        ),
      ),
    );
    const w = mount(CodeEditorPanel, {
      props: {
        connectionId: "c1",
        config: {
          language: "yaml",
          initialContent: "apiVersion: v1\nkind: Pod\n",
          saveRouteId: "kubernetes.resource.apply",
          saveMethod: "POST",
          dryRunKey: "dryRun",
          refreshField: "content",
        },
      },
    });
    await flushPromises();
    mockCodeMirror.value = "apiVersion: v1\nkind: Service\n";
    mockCodeMirror.onChange?.(mockCodeMirror.value);
    await nextTick();
    await w
      .findAll("button")
      .find((button) => button.text() === "Review changes")!
      .trigger("click");
    await flushPromises();

    // The diff's modified side is the server's would-be result, not the raw edit.
    expect(mockCodeMirror.diffOptions).toMatchObject({
      original: "apiVersion: v1\nkind: Pod\n",
      modified: "apiVersion: v1\nkind: Pod\nstatus: {}\n",
    });
    w.unmount();
  });

  it("opens a code editor diff only after content changes", async () => {
    const w = mount(CodeEditorPanel, {
      props: {
        connectionId: "c1",
        config: {
          language: "yaml",
          initialContent: "apiVersion: v1\nkind: Pod\n",
          saveRouteId: "kubernetes.resource.apply",
          saveMethod: "POST",
        },
      },
    });
    await flushPromises();

    expect(
      w.findAll("button").some((button) => button.text() === "Review changes"),
    ).toBe(false);

    mockCodeMirror.value = "apiVersion: v1\nkind: Service\n";
    mockCodeMirror.onChange?.(mockCodeMirror.value);
    await nextTick();

    await w
      .findAll("button")
      .find((button) => button.text() === "Review changes")!
      .trigger("click");
    await flushPromises();

    expect(mockCodeMirror.diffOptions).toMatchObject({
      original: "apiVersion: v1\nkind: Pod\n",
      modified: "apiVersion: v1\nkind: Service\n",
      language: "yaml",
      collapseUnchanged: true,
    });
    const dialog = w.findComponent(Dialog);
    const dialogPt = dialog.props("pt") as {
      root: string;
      content: string;
    };
    expect((dialog.vm.$attrs.style as { width?: string }).width).toBe("88vw");
    expect(dialog.props("breakpoints")).toMatchObject({
      "1199px": "94vw",
      "575px": "100vw",
    });
    expect(dialog.props("closeButtonProps")).toMatchObject({
      "aria-label": "Close diff review",
      title: "Close diff review",
    });
    expect(dialog.props("maximizable")).toBeFalsy();
    expect(dialogPt.root).toContain("max-w-6xl");
    expect(dialogPt.content).toContain("overflow-hidden");
    expect(dialogPt.content).toContain("p-0");
    w.unmount();
  });

  it("runs the statement at the cursor, or the selection, and everything on Run all", async () => {
    const text = "SELECT 1;\nSELECT 2;";
    mockCodeMirror.value = text;
    mockCodeMirror.selection = { from: 12, to: 12 };
    const w = mount(QueryEditorPanel, {
      props: { ...props, config: { runAtCursor: true } },
    });
    await flushPromises();
    const ws = FakeWS.instances[0];
    ws.emit("open");
    await flushPromises();

    await w.get('[data-test="query-panel"]').trigger("keydown", {
      key: "Enter",
      ctrlKey: true,
    });
    let sent = JSON.parse(ws.sent.at(-1)!);
    expect(sent).toMatchObject({ query: text, cursor: 12 });
    expect(w.get('[data-test="query-run-button"]').attributes("title")).toMatch(
      /^Run all statements .*(Ctrl\+Enter|⌘↵) runs the statement at the cursor$/,
    );
    ws.emit("message", {
      data: JSON.stringify({
        requestId: sent.requestId,
        columns: ["n"],
        rows: [[2]],
        statements: [
          {
            columns: ["n"],
            rows: [[2]],
            statement: "SELECT 2",
            range: { from: 10, to: 18 },
          },
        ],
      }),
    });
    await flushPromises();
    expect(mockCodeMirror.marks).toEqual([
      { from: 10, to: 18, kind: "executed", line: true },
      { from: 10, to: 18, kind: "executed" },
    ]);

    mockCodeMirror.selection = { from: 0, to: 8 };
    await w.get('[data-test="query-run-button"]').trigger("click");
    sent = JSON.parse(ws.sent.at(-1)!);
    expect(sent.query).toBe("SELECT 1");
    expect(sent.cursor).toBeUndefined();
    ws.emit("message", {
      data: JSON.stringify({
        requestId: sent.requestId,
        columns: [],
        rows: [],
      }),
    });
    await flushPromises();

    mockCodeMirror.selection = { from: 3, to: 3 };
    await w.get('[data-test="query-panel"]').trigger("keydown", {
      key: "Enter",
      ctrlKey: true,
      shiftKey: true,
    });
    sent = JSON.parse(ws.sent.at(-1)!);
    expect(sent.query).toBe(text);
    expect(sent.cursor).toBeUndefined();
    ws.emit("message", {
      data: JSON.stringify({
        requestId: sent.requestId,
        columns: [],
        rows: [],
      }),
    });
    await flushPromises();

    await w.get('[data-test="query-run-button"]').trigger("click");
    sent = JSON.parse(ws.sent.at(-1)!);
    expect(sent.query).toBe(text);
    expect(sent.cursor).toBeUndefined();
    w.unmount();
  });

  it("shows a failed statement in the error pane, marks it and drops the stale result", async () => {
    mockCodeMirror.value = "SELECT 1;\nSELECT * FROM nope";
    mockCodeMirror.selection = { from: 0, to: 0 };
    const w = mount(QueryEditorPanel, { props });
    await flushPromises();
    const ws = FakeWS.instances[0];
    ws.emit("open");
    await flushPromises();
    await w.get('[data-test="query-run-button"]').trigger("click");
    let sent = JSON.parse(ws.sent.at(-1)!);
    ws.emit("message", {
      data: JSON.stringify({
        requestId: sent.requestId,
        columns: ["n"],
        rows: [[1]],
      }),
    });
    await flushPromises();
    expect(w.findAll("tbody tr")).toHaveLength(1);

    await w.get('[data-test="query-run-button"]').trigger("click");
    sent = JSON.parse(ws.sent.at(-1)!);
    ws.emit("message", {
      data: JSON.stringify({
        requestId: sent.requestId,
        error: 'ERROR: relation "nope" does not exist (SQLSTATE 42P01)',
        statementIndex: 0,
        statementRange: { from: 10, to: 28 },
        errorRange: { from: 24, to: 28 },
      }),
    });
    await flushPromises();
    expect(w.find("tbody").exists()).toBe(false);
    const pane = w.get('[data-test="query-error-pane"]');
    expect(pane.get('[data-test="query-error-message"]').text()).toBe(
      'ERROR: relation "nope" does not exist',
    );
    expect(pane.text()).toContain("SQLSTATE 42P01");
    expect(pane.text()).toContain("SELECT * FROM nope");
    expect(pane.text()).not.toContain("unavailable");
    expect(mockCodeMirror.marks).toContainEqual({
      from: 24,
      to: 28,
      kind: "error",
      message: 'ERROR: relation "nope" does not exist (SQLSTATE 42P01)',
    });
    expect(pane.find('[data-test="query-error-locate"]').exists()).toBe(true);
    w.unmount();
  });

  it("renders an explain plan as an indented tree", async () => {
    mockCodeMirror.value = "SELECT * FROM t";
    const w = mount(QueryEditorPanel, {
      props: { ...props, config: { explain: true, runAtCursor: true } },
    });
    await flushPromises();
    const ws = FakeWS.instances[0];
    ws.emit("open");
    await flushPromises();
    const explain = w.get('[data-test="query-explain-button"]');
    // Its text label is hidden on narrow toolbars, so the name must not depend on it.
    expect(explain.attributes("aria-label")).toBe("Explain");
    await explain.trigger("click");
    const sent = JSON.parse(ws.sent.at(-1)!);
    expect(sent.explain).toBe("plan");
    ws.emit("message", {
      data: JSON.stringify({
        requestId: sent.requestId,
        columns: [],
        rows: [],
        plan: {
          columns: [{ key: "cost", label: "Cost", numeric: true }],
          nodes: [
            {
              title: "Hash Join",
              values: { cost: 35.5 },
              children: [
                {
                  title: "Seq Scan",
                  detail: ["on public.t"],
                  values: { cost: 20 },
                },
              ],
            },
          ],
        },
      }),
    });
    await flushPromises();
    const nodes = w
      .findAll('[data-test="query-plan-node"]')
      .map((n) => n.text());
    expect(nodes).toEqual(["Hash Join", "Seq Scan"]);
    expect(w.text()).toContain("on public.t");
    await w.get('[aria-label="Collapse step"]').trigger("click");
    expect(w.findAll('[data-test="query-plan-node"]')).toHaveLength(1);
    w.unmount();
  });

  it("shows a statement without a result set as its summary, not an empty grid", async () => {
    const w = mount(QueryEditorPanel, { props });
    await flushPromises();

    FakeWS.instances[0].emit("open");
    FakeWS.instances[0].emit("message", {
      data: JSON.stringify({
        columns: [],
        rows: [],
        commandTag: "INSERT 0 1",
        elapsedMs: 3,
      }),
    });
    await flushPromises();

    const done = w.get('[data-test="query-result-done"]');
    expect(done.attributes("role")).toBe("status");
    expect(done.text().replace(/\s+/g, " ")).toBe("1 row inserted · 3 ms");
    expect(w.find('[data-test="query-result-toolbar"]').exists()).toBe(false);
    expect(w.text()).not.toContain("No rows.");
    w.unmount();
  });

  it("shows the result summary and export in the result toolbar", async () => {
    const w = mount(QueryEditorPanel, {
      props: { ...props, config: { exportable: true } },
    });
    await flushPromises();

    FakeWS.instances[0].emit("open");
    FakeWS.instances[0].emit("message", {
      data: JSON.stringify({
        columns: ["repository_with_a_long_column_name"],
        rows: [["shellcn"]],
        rowCount: 1,
      }),
    });
    await flushPromises();

    const toolbar = w.get('[data-test="query-result-toolbar"]');
    expect(toolbar.get('[data-test="query-result-summary"]').text()).toBe(
      "1 row",
    );
    expect(toolbar.find('[data-test="query-export-button"]').exists()).toBe(
      true,
    );
    w.unmount();
  });

  it("refreshes query editor completions when source context changes", async () => {
    installFetch((url) => {
      if (url.includes("/tickets")) {
        return { status: 201, body: { ticket: "t1" } };
      }
      if (url.includes("sql.complete")) {
        const schema = new URL(url, "http://h").searchParams.get("p.schema");
        return {
          body: {
            items: [
              { label: schema === "audit" ? "audit_log" : "public_user" },
            ],
          },
        };
      }
      return { body: { columns: [], rows: [] } };
    });

    const w = mount(QueryEditorPanel, {
      props: {
        ...props,
        source: {
          routeId: "postgres.query",
          method: "WS",
          params: { schema: "public" },
        },
        config: { completionRouteId: "sql.complete", language: "sql" },
      },
    });
    await flushPromises();

    expect(mockCodeMirror.completionSets.at(-1)).toMatchObject({
      labels: ["public_user"],
      language: "sql",
    });

    await w.setProps({
      source: {
        routeId: "postgres.query",
        method: "WS",
        params: { schema: "audit" },
      },
    });
    await flushPromises();

    expect(mockCodeMirror.languageSets.at(-1)).toBe("sql");
    expect(mockCodeMirror.completionSets.at(-1)).toMatchObject({
      labels: ["audit_log"],
      language: "sql",
    });
    w.unmount();
  });

  it("clears a previous query error after a successful result", async () => {
    const w = mount(QueryEditorPanel, { props });
    await flushPromises();

    FakeWS.instances[0].emit("open");
    FakeWS.instances[0].emit("message", {
      data: JSON.stringify({ error: "bad query" }),
    });
    await flushPromises();
    expect(w.text()).toContain("bad query");

    FakeWS.instances[0].emit("message", {
      data: JSON.stringify({ columns: ["ok"], rows: [[1]], rowCount: 1 }),
    });
    await flushPromises();
    expect(w.text()).not.toContain("bad query");
    expect(w.text()).toContain("1 row");
    w.unmount();
  });

  it("resets query editor state when the query context changes", async () => {
    const w = mount(QueryEditorPanel, {
      props: {
        ...props,
        source: {
          routeId: "postgresql.query",
          method: "WS" as const,
          params: { database: "a" },
        },
        config: { initialQuery: "select * from a;" },
        resource: { kind: "table", name: "a", uid: "a.public.t" },
      },
    });
    await flushPromises();

    FakeWS.instances[0].emit("open");
    FakeWS.instances[0].emit("message", {
      data: JSON.stringify({ error: "context a failed" }),
    });
    await flushPromises();
    expect(w.text()).toContain("context a failed");

    await w.setProps({
      source: {
        routeId: "postgresql.query",
        method: "WS" as const,
        params: { database: "b" },
      },
      config: { initialQuery: "select * from b;" },
      resource: { kind: "table", name: "b", uid: "b.public.t" },
    });
    await flushPromises();

    expect(w.text()).not.toContain("context a failed");
    w.unmount();
  });
});

describe("query editor results", () => {
  const sqlProps = {
    connectionId: "c1",
    source: {
      routeId: "postgresql.query",
      method: "WS" as const,
      params: { database: "shop" },
    },
    config: { cancelRouteId: "postgresql.query.cancel" },
  };

  async function runQuery(w: ReturnType<typeof mount>, ws: FakeWS) {
    await flushPromises();
    await w
      .findAll("button")
      .find((button) => button.text().includes("Execute"))!
      .trigger("click");
    await flushPromises();
    return JSON.parse(ws.sent.at(-1)!) as { requestId: string };
  }

  it("shows the kept rows while the rest of a result is discarded, then the final result", async () => {
    mockCodeMirror.value = "select * from big";
    const w = mount(QueryEditorPanel, { props: sqlProps });
    await flushPromises();
    const ws = FakeWS.instances[0];
    ws.emit("open");
    const { requestId } = await runQuery(w, ws);
    const kept = {
      columns: ["n"],
      rows: [[1], [2]],
      truncated: true,
      rowLimit: 2,
    };
    ws.emit("message", {
      data: JSON.stringify({
        requestId,
        progress: true,
        statements: [kept],
        rowsRead: 12345,
      }),
    });
    await flushPromises();
    const status = w.find('[data-test="query-draining"]');
    expect(status.exists()).toBe(true);
    expect(status.text()).toContain("Showing 2 rows");
    expect(status.text()).toContain("12,345 read");
    expect(status.attributes("role")).toBe("status");
    expect(w.text()).toContain("Cancel");
    expect(w.findAll("tbody tr").length).toBeGreaterThanOrEqual(2);

    ws.emit("message", {
      data: JSON.stringify({ requestId, ...kept, rowCount: 2 }),
    });
    await flushPromises();
    expect(w.find('[data-test="query-draining"]').exists()).toBe(false);
    w.unmount();
  });

  it("keeps the first rows when reading past the limit times out", async () => {
    mockCodeMirror.value = "select * from big";
    const w = mount(QueryEditorPanel, { props: sqlProps });
    await flushPromises();
    const ws = FakeWS.instances[0];
    ws.emit("open");
    const { requestId } = await runQuery(w, ws);
    const kept = {
      columns: ["n"],
      rows: [[1], [2]],
      truncated: true,
      rowLimit: 2,
    };
    ws.emit("message", {
      data: JSON.stringify({
        requestId,
        error:
          "query timed out after 2s while reading past the row limit; the statement did not complete, the first 2 rows are shown",
        statementIndex: 0,
        statements: [kept],
      }),
    });
    await flushPromises();
    expect(w.text()).toContain("the first 2 rows are shown");
    expect(w.find('[data-test="query-draining"]').exists()).toBe(false);
    expect(w.findAll("tbody tr").length).toBeGreaterThanOrEqual(2);
    w.unmount();
  });

  it("gives each editor its own stream and closes it after unmount", async () => {
    const a = mount(QueryEditorPanel, { props: sqlProps });
    const b = mount(QueryEditorPanel, { props: sqlProps });
    await flushPromises();
    expect(FakeWS.instances).toHaveLength(2);
    vi.useFakeTimers();
    try {
      a.unmount();
      vi.advanceTimersByTime(STREAM_CHANNEL_RELEASE_GRACE_MS);
      expect(FakeWS.instances[0].closed).toBe(true);
      expect(FakeWS.instances[1].closed).toBe(false);
    } finally {
      vi.useRealTimers();
    }
    b.unmount();
  });

  it("correlates frames by requestId and cancels only its own request", async () => {
    const posts: unknown[] = [];
    installFetch((url, init) => {
      if (url.includes("/tickets"))
        return { status: 201, body: { ticket: "t1" } };
      if (init?.method === "POST") posts.push(JSON.parse(init.body as string));
      return { body: { ok: true } };
    });
    mockCodeMirror.value = "select pg_sleep(10)";
    const w = mount(QueryEditorPanel, { props: sqlProps });
    await flushPromises();
    const ws = FakeWS.instances[0];
    ws.emit("open");
    const { requestId } = await runQuery(w, ws);
    expect(requestId).toBeTruthy();

    ws.emit("message", {
      data: JSON.stringify({
        requestId: "someone-else",
        columns: ["x"],
        rows: [["stale"]],
      }),
    });
    await flushPromises();
    expect(w.text()).not.toContain("stale");

    await w
      .findAll("button")
      .find((button) => button.text().includes("Cancel"))!
      .trigger("click");
    await flushPromises();
    expect(posts).toContainEqual({ requestId });

    ws.emit("message", {
      data: JSON.stringify({
        requestId,
        error: "query cancelled",
        statementIndex: 0,
      }),
    });
    await flushPromises();
    expect(w.text()).toContain("query cancelled");
    w.unmount();
  });

  it("hides Cancel when the stream has no cancel route", async () => {
    mockCodeMirror.value = '{"ping":1}';
    const w = mount(QueryEditorPanel, {
      props: { ...sqlProps, config: {} },
    });
    await flushPromises();
    FakeWS.instances[0].emit("open");
    await runQuery(w, FakeWS.instances[0]);
    expect(
      w.findAll("button").some((button) => button.text().includes("Cancel")),
    ).toBe(false);
    w.unmount();
  });

  it("shows types, NULL, truncation and every statement result", async () => {
    mockCodeMirror.value = "select 1; select 2";
    const w = mount(QueryEditorPanel, { props: sqlProps });
    await flushPromises();
    const ws = FakeWS.instances[0];
    ws.emit("open");
    const { requestId } = await runQuery(w, ws);
    ws.emit("message", {
      data: JSON.stringify({
        requestId,
        statements: [
          {
            statement: "update t",
            columns: [],
            rows: [],
            commandTag: "UPDATE 2",
          },
          {
            statement: "select",
            columns: ["id", "note", "word"],
            columnTypes: ["int8", "text", "text"],
            rows: [
              ["9007199254740993", null, "NULL"],
              ["2", "", "x"],
            ],
            truncated: true,
            rowLimit: 2,
          },
        ],
      }),
    });
    await flushPromises();

    expect(w.findAll('[data-test="query-statement-tab"]')).toHaveLength(2);
    expect(w.find('[data-test="query-result-limited"]').text()).toContain(
      "first 2 rows",
    );
    expect(
      w.findAll('[data-test="query-column-type"]').map((t) => t.text()),
    ).toEqual(["int8", "text", "text"]);
    expect(w.findAll('[data-test="query-cell-null"]')).toHaveLength(1);
    expect(w.text()).toContain("9007199254740993");
    w.unmount();
  });

  it("stops running when the stream drops before the answer", async () => {
    mockCodeMirror.value = "select pg_sleep(10)";
    const w = mount(QueryEditorPanel, { props: sqlProps });
    await flushPromises();
    const ws = FakeWS.instances[0];
    ws.emit("open");
    await runQuery(w, ws);
    expect(w.findAll("button").some((b) => b.text().includes("Cancel"))).toBe(
      true,
    );

    ws.emit("close", { code: 1006 });
    await flushPromises();

    expect(w.findAll("button").some((b) => b.text().includes("Cancel"))).toBe(
      false,
    );
    expect(w.text()).toContain("connection to the database was lost");
    w.unmount();
  });

  it("flags an open transaction and says when it was lost", async () => {
    mockCodeMirror.value = "begin; update t set a = 1";
    const w = mount(QueryEditorPanel, {
      props: sqlProps,
      global: { provide: { [closeScopeKey as symbol]: () => scopeC1 } },
    });
    await flushPromises();
    const ws = FakeWS.instances[0];
    ws.emit("open");
    const { requestId } = await runQuery(w, ws);
    ws.emit("message", {
      data: JSON.stringify({
        requestId,
        columns: [],
        rows: [],
        commandTag: "UPDATE 1",
        inTransaction: true,
      }),
    });
    await flushPromises();
    expect(w.find('[data-test="query-open-transaction"]').exists()).toBe(true);
    expect(useCloseGuardsStore().reasonsForConnection("c1")).toHaveLength(1);

    ws.emit("close", { code: 1006 });
    await flushPromises();
    expect(w.find('[data-test="query-open-transaction"]').exists()).toBe(false);
    expect(w.text()).toContain("open transaction was rolled back");
    expect(useCloseGuardsStore().reasonsForConnection("c1")).toEqual([]);
    w.unmount();
  });

  it("says a prepared transaction stays on the server", async () => {
    mockCodeMirror.value = "xa prepare 'x'";
    const w = mount(QueryEditorPanel, {
      props: sqlProps,
      global: { provide: { [closeScopeKey as symbol]: () => scopeC1 } },
    });
    await flushPromises();
    const ws = FakeWS.instances[0];
    ws.emit("open");
    const { requestId } = await runQuery(w, ws);
    ws.emit("message", {
      data: JSON.stringify({
        requestId,
        columns: [],
        rows: [],
        inTransaction: true,
        transactionPrepared: true,
      }),
    });
    await flushPromises();
    const [reason] = useCloseGuardsStore().reasonsForConnection("c1");
    expect(reason).toContain("prepared");
    expect(reason).not.toContain("will be rolled back");

    ws.emit("close", { code: 1006 });
    await flushPromises();
    expect(w.text()).toContain("prepared transaction stays on the server");
    w.unmount();
  });

  it("does not hold its tab open for unsaved query text alone", async () => {
    mockCodeMirror.value = "select 1";
    const w = mount(QueryEditorPanel, {
      props: sqlProps,
      global: { provide: { [closeScopeKey as symbol]: () => scopeC1 } },
    });
    await flushPromises();
    const ws = FakeWS.instances[0];
    ws.emit("open");
    mockCodeMirror.onChange?.("select 2 -- edited");
    await flushPromises();
    expect(useCloseGuardsStore().reasonsForConnection("c1")).toEqual([]);
    w.unmount();
  });

  it("is never evicted by the live budget while a transaction is open", async () => {
    const shown = ref(true);
    const Other = defineComponent({ render: () => h("p", "other") });
    const Host = defineComponent({
      setup: () => () =>
        h(KeepAlive, null, {
          default: () =>
            shown.value ? h(QueryEditorPanel, sqlProps) : h(Other),
        }),
    });
    mockCodeMirror.value = "begin";
    const w = mount(Host);
    await flushPromises();
    const ws = FakeWS.instances[0];
    ws.emit("open");
    const frame = async (inTransaction: boolean) => {
      shown.value = true;
      await nextTick();
      const { requestId } = await runQuery(w, ws);
      ws.emit("message", {
        data: JSON.stringify({
          requestId,
          columns: [],
          rows: [],
          inTransaction,
        }),
      });
      await flushPromises();
      shown.value = false;
      await nextTick();
    };
    const budget = useLiveBudgetStore();
    budget.limit = 2;

    await frame(true);
    budget.register("a", { title: "A", evict: vi.fn() });
    budget.register("b", { title: "B", evict: vi.fn() });
    expect(ws.closed).toBe(false);

    await frame(false);
    budget.register("c", { title: "C", evict: vi.fn() });
    budget.register("d", { title: "D", evict: vi.fn() });
    expect(ws.closed).toBe(true);
  });

  it("runs in manual commit and commits without losing the results", async () => {
    mockCodeMirror.value = "update t set a = 1 returning a";
    const w = mount(QueryEditorPanel, { props: sqlProps });
    await flushPromises();
    const ws = FakeWS.instances[0];
    ws.emit("open");
    ws.emit("message", {
      data: JSON.stringify({ info: { readOnly: false, transactions: true } }),
    });
    await flushPromises();
    expect(w.find('[data-test="query-commit-mode"]').exists()).toBe(true);
    w.findComponent(QueryToolbar).vm.$emit("update:manualCommit", true);
    await flushPromises();
    const { requestId } = await runQuery(w, ws);
    expect(JSON.parse(ws.sent.at(-1)!).manualCommit).toBe(true);
    ws.emit("message", {
      data: JSON.stringify({
        requestId,
        columns: ["a"],
        rows: [[1]],
        rowCount: 1,
        inTransaction: true,
      }),
    });
    await flushPromises();
    await w.get('[data-test="query-commit"]').trigger("click");
    await flushPromises();
    const commit = JSON.parse(ws.sent.at(-1)!);
    expect(commit.query).toBe("COMMIT");
    ws.emit("message", {
      data: JSON.stringify({
        requestId: commit.requestId,
        columns: [],
        rows: [],
        commandTag: "COMMIT",
      }),
    });
    await flushPromises();
    expect(w.find('[data-test="query-transaction-controls"]').exists()).toBe(
      false,
    );
    expect(w.findAll("tbody tr")).toHaveLength(1);
  });

  it("shows a read-only badge instead of the commit mode", async () => {
    const w = mount(QueryEditorPanel, { props: sqlProps });
    await flushPromises();
    const ws = FakeWS.instances[0];
    ws.emit("open");
    ws.emit("message", {
      data: JSON.stringify({ info: { readOnly: true, transactions: false } }),
    });
    await flushPromises();
    expect(w.find('[data-test="query-read-only"]').exists()).toBe(true);
    expect(w.find('[data-test="query-commit-mode"]').exists()).toBe(false);
  });

  it("asks before its tab closes while a transaction is open", async () => {
    mockCodeMirror.value = "begin";
    const w = mount(QueryEditorPanel, {
      props: sqlProps,
      global: { provide: { [closeScopeKey as symbol]: () => "dock:c1:q" } },
    });
    await flushPromises();
    const guards = useCloseGuardsStore();
    expect(guards.reasonsFor("dock:c1:q")).toEqual([]);
    const ws = FakeWS.instances[0];
    ws.emit("open");
    const { requestId } = await runQuery(w, ws);
    ws.emit("message", {
      data: JSON.stringify({
        requestId,
        columns: [],
        rows: [],
        inTransaction: true,
      }),
    });
    await flushPromises();
    expect(guards.reasonsFor("dock:c1:q").join(" ")).toContain(
      "open transaction",
    );
    w.unmount();
    expect(guards.reasonsFor("dock:c1:q")).toEqual([]);
  });

  it("warns when the database committed the open transaction on its own", async () => {
    mockCodeMirror.value = "create table t (a int)";
    const w = mount(QueryEditorPanel, {
      props: sqlProps,
      global: { provide: { [closeScopeKey as symbol]: () => scopeC1 } },
    });
    await flushPromises();
    const ws = FakeWS.instances[0];
    ws.emit("open");
    const toast = (
      w.vm as unknown as { $toast: { add: (message: unknown) => void } }
    ).$toast;
    const added = vi.spyOn(toast, "add");
    const { requestId } = await runQuery(w, ws);
    ws.emit("message", {
      data: JSON.stringify({
        requestId,
        columns: [],
        rows: [],
        notice: "CREATE committed the open transaction",
      }),
    });
    await flushPromises();
    expect(added).toHaveBeenCalledWith(
      expect.objectContaining({
        severity: "warn",
        summary: "Transaction committed",
        detail: "CREATE committed the open transaction",
      }),
    );
    added.mockRestore();
    w.unmount();
  });

  it("warns when a tab with an open transaction closes", async () => {
    mockCodeMirror.value = "begin";
    const w = mount(QueryEditorPanel, {
      props: sqlProps,
      global: { provide: { [closeScopeKey as symbol]: () => scopeC1 } },
    });
    await flushPromises();
    const ws = FakeWS.instances[0];
    ws.emit("open");
    const { requestId } = await runQuery(w, ws);
    ws.emit("message", {
      data: JSON.stringify({
        requestId,
        columns: [],
        rows: [],
        inTransaction: true,
      }),
    });
    await flushPromises();
    const toast = (
      w.vm as unknown as { $toast: { add: (message: unknown) => void } }
    ).$toast;
    const added = vi.spyOn(toast, "add");

    w.unmount();

    expect(added).toHaveBeenCalledWith(
      expect.objectContaining({
        severity: "warn",
        summary: "Open transaction rolled back",
      }),
    );
    expect(useCloseGuardsStore().reasonsForConnection("c1")).toEqual([]);
    added.mockRestore();
  });
});
