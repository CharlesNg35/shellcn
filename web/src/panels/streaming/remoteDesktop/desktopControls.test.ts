import {
  afterEach,
  beforeAll,
  beforeEach,
  describe,
  expect,
  it,
  vi,
} from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { useAuthStore } from "@/stores/auth";
import { userStorageKey } from "@/composables/useUserStorage";
import { KEY_COMBOS, keysymFor } from "./keys";
import { connectNoVNCDesktop } from "./novncClient";
import type { RemoteDesktopHooks } from "./types";

const rfbs: FakeRFB[] = [];

class FakeRFB {
  scaleViewport = false;
  clipViewport = false;
  resizeSession = false;
  viewOnly = false;
  qualityLevel = 6;
  compressionLevel = 2;
  background = "";
  keys: Array<[number, string | null, boolean | undefined]> = [];
  pasted: string[] = [];
  focused = 0;
  blurred = 0;
  listeners = new Map<string, Array<(e: CustomEvent) => void>>();
  constructor() {
    rfbs.push(this);
  }
  addEventListener(type: string, fn: (e: CustomEvent) => void) {
    this.listeners.set(type, [...(this.listeners.get(type) ?? []), fn]);
  }
  emit(type: string, detail?: unknown) {
    for (const fn of this.listeners.get(type) ?? [])
      fn(new CustomEvent(type, { detail }));
  }
  sendKey(keysym: number, code: string | null, down?: boolean) {
    if (!this.viewOnly) this.keys.push([keysym, code, down]);
  }
  clipboardPasteFrom(text: string) {
    this.pasted.push(text);
  }
  focus() {
    this.focused += 1;
  }
  blur() {
    this.blurred += 1;
  }
  disconnects = 0;
  disconnect() {
    this.disconnects += 1;
  }
}

vi.mock("@novnc/novnc", () => ({ default: FakeRFB }));

const sockets: FakeSocket[] = [];

class FakeSocket extends EventTarget {
  binaryType = "blob";
  constructor() {
    super();
    sockets.push(this);
  }
  send() {}
  close() {}
}

function dropSocket(code: number): void {
  sockets
    .at(-1)!
    .dispatchEvent(Object.assign(new Event("close"), { code, reason: "" }));
}

beforeEach(() => {
  rfbs.length = 0;
  sockets.length = 0;
  vi.stubGlobal("WebSocket", FakeSocket);
});
afterEach(() => vi.unstubAllGlobals());

function hooks(): RemoteDesktopHooks & { clips: string[] } {
  const clips: string[] = [];
  return {
    status: () => {},
    error: () => {},
    clipboard: (t) => clips.push(t),
    clips,
  };
}

async function connect(config = {}) {
  const h = hooks();
  const session = await connectNoVNCDesktop({
    target: document.createElement("div"),
    url: "ws://x",
    config,
    hooks: h,
  });
  return { session, rfb: rfbs.at(-1)!, hooks: h };
}

describe("remote desktop keys", () => {
  it("maps typed characters to keysyms", () => {
    expect(keysymFor("a")).toBe(0x61);
    expect(keysymFor("é")).toBe(0xe9);
    expect(keysymFor("€")).toBe(0x010020ac);
    expect(keysymFor("\n")).toBe(0xff0d);
    expect(keysymFor("\u0007")).toBeNull();
  });

  it("offers Ctrl+Alt+Del with physical key codes", () => {
    const cad = KEY_COMBOS.find((c) => c.id === "cad")!;
    expect(cad.keys.map((k) => k.code)).toEqual([
      "ControlLeft",
      "AltLeft",
      "Delete",
    ]);
  });
});

describe("noVNC adapter", () => {
  it("presses a combination in order and releases it in reverse", async () => {
    const { session, rfb } = await connect();
    session.sendCombo(KEY_COMBOS.find((c) => c.id === "cad")!.keys);
    expect(rfb.keys).toEqual([
      [0xffe3, "ControlLeft", true],
      [0xffe9, "AltLeft", true],
      [0xffff, "Delete", true],
      [0xffff, "Delete", false],
      [0xffe9, "AltLeft", false],
      [0xffe3, "ControlLeft", false],
    ]);
  });

  it("switches scaling modes and only resizes the remote when allowed", async () => {
    const fixed = await connect({ resize: false });
    fixed.session.setScaleMode("actual");
    expect(fixed.rfb.scaleViewport).toBe(false);
    fixed.session.setScaleMode("remote");
    expect(fixed.rfb.resizeSession).toBe(false);
    expect(fixed.rfb.scaleViewport).toBe(true);

    const resizable = await connect({ resize: true });
    resizable.session.setScaleMode("remote");
    expect(resizable.rfb.resizeSession).toBe(true);
    resizable.session.setScaleMode("fit");
    expect(resizable.rfb.resizeSession).toBe(false);
  });

  it("leaves the letterbox to the panel", async () => {
    const { rfb } = await connect();
    expect(rfb.background).toBe("transparent");
  });

  it("maps quality presets to RFB levels", async () => {
    const { session, rfb } = await connect();
    session.setQuality("low");
    expect([rfb.qualityLevel, rfb.compressionLevel]).toEqual([2, 9]);
    session.setQuality("high");
    expect([rfb.qualityLevel, rfb.compressionLevel]).toEqual([9, 1]);
  });

  it("types text as keysyms and normalises line endings", async () => {
    const { session, rfb } = await connect();
    session.typeText("Hé\r\n");
    expect(rfb.keys.map(([keysym]) => keysym)).toEqual([0x48, 0xe9, 0xff0d]);
  });

  it("syncs the clipboard only when the protocol declares it", async () => {
    const plain = await connect({ clipboard: false });
    plain.session.sendClipboard("x");
    plain.rfb.emit("clipboard", { text: "remote" });
    expect(plain.rfb.pasted).toEqual([]);
    expect(plain.hooks.clips).toEqual([]);

    const synced = await connect({ clipboard: true });
    synced.session.sendClipboard("local");
    synced.rfb.emit("clipboard", { text: "remote" });
    expect(synced.rfb.pasted).toEqual(["local"]);
    expect(synced.hooks.clips).toEqual(["remote"]);
  });

  it("does not disconnect a session the server already ended", async () => {
    const { session, rfb } = await connect();
    rfb.emit("disconnect", { clean: false });
    session.disconnect();
    expect(rfb.disconnects).toBe(0);

    const live = await connect();
    live.session.disconnect();
    live.session.disconnect();
    expect(live.rfb.disconnects).toBe(1);
  });

  it("blocks input in view-only mode", async () => {
    const { session, rfb } = await connect({ clipboard: true });
    session.setViewOnly(true);
    expect(rfb.viewOnly).toBe(true);
    session.sendCombo(KEY_COMBOS[0].keys);
    session.typeText("x");
    session.sendClipboard("x");
    expect(rfb.keys).toEqual([]);
    expect(rfb.pasted).toEqual([]);
  });
});

describe("remote desktop panel toolbar", () => {
  // The panel's first import is slow under host load; pay it here, not inside
  // whichever test happens to mount first.
  beforeAll(() => import("../RemoteDesktopPanel.vue"), 60_000);

  async function mountPanel(
    config = {},
    connectionConfig: Record<string, unknown> = {},
  ) {
    const pinia = createPinia();
    setActivePinia(pinia);
    useAuthStore().user = { id: "u1", username: "u1", roles: [] };
    const { useConnectionsStore } = await import("@/stores/connections");
    useConnectionsStore().connections = [
      {
        id: "c1",
        name: "desk",
        protocol: "vnc",
        transport: "direct",
        config: connectionConfig,
      } as never,
    ];
    vi.stubGlobal(
      "fetch",
      vi.fn(
        async () =>
          new Response(JSON.stringify({ url: "/ws", ticket: "t" }), {
            status: 200,
            headers: { "Content-Type": "application/json" },
          }),
      ),
    );
    const { default: RemoteDesktopPanel } =
      await import("../RemoteDesktopPanel.vue");
    const w = mount(RemoteDesktopPanel, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        source: { routeId: "vnc.desktop", method: "WS" },
        config,
      },
      global: { plugins: [pinia] },
    });
    await flushPromises();
    const rfb = rfbs.at(-1)!;
    rfb.emit("connect");
    await flushPromises();
    return { w, rfb };
  }

  it("applies saved preferences when the desktop connects and toggles view-only", async () => {
    localStorage.setItem(
      userStorageKey("u1", "desktop.display"),
      JSON.stringify({ last: { scale: "actual" }, connections: {} }),
    );
    const { w, rfb } = await mountPanel();
    expect(rfb.scaleViewport).toBe(false);

    const viewOnly = w.get('[aria-label="View only"]');
    await viewOnly.trigger("click");
    await flushPromises();
    expect(rfb.viewOnly).toBe(true);
    expect(viewOnly.attributes("aria-pressed")).toBe("true");
    w.unmount();
    localStorage.clear();
  });

  it("locks view-only on when the connection is view only at the gateway", async () => {
    const { w, rfb } = await mountPanel(
      { clipboard: true, viewOnlyField: "view_only" },
      { view_only: true },
    );
    expect(rfb.viewOnly).toBe(true);
    const toggle = w.get('[aria-label="View only, set by the connection"]');
    expect(toggle.attributes("disabled")).toBeDefined();
    expect(toggle.attributes("aria-pressed")).toBe("true");
    expect(w.text()).toContain("View only");
    expect(
      w.get('[aria-label="Send special keys"]').attributes("disabled"),
    ).toBeDefined();

    await w.get('[aria-label="Clipboard and paste"]').trigger("click");
    await flushPromises();
    const popover = document.body;
    expect(popover.querySelector("textarea")?.disabled).toBe(true);
    const paste = [...popover.querySelectorAll("button")].find((b) =>
      b.textContent?.includes("Paste from my clipboard"),
    );
    expect(paste?.disabled).toBe(true);
    const sync = popover.querySelector(
      '[role="switch"], input[type="checkbox"]',
    ) as HTMLInputElement | null;
    expect(sync?.disabled).toBe(true);
    w.unmount();
  });

  it("hands keyboard focus to the remote session when the viewport is tabbed to", async () => {
    const { w, rfb } = await mountPanel();
    const before = rfb.focused;
    (w.get('[role="application"]').element as HTMLElement).focus();
    expect(rfb.focused).toBe(before + 1);
    w.unmount();
  });

  it("releases keyboard focus to the toolbar on Ctrl+Alt+Shift", async () => {
    const { w, rfb } = await mountPanel();
    const viewport = w.get('[role="application"]');
    expect(viewport.attributes("aria-describedby")).toBeTruthy();
    viewport.element.dispatchEvent(
      new KeyboardEvent("keydown", {
        key: "Shift",
        ctrlKey: true,
        altKey: true,
        shiftKey: true,
        bubbles: true,
      }),
    );
    await flushPromises();
    expect(rfb.blurred).toBe(1);
    expect(
      w
        .get('[aria-label="Remote desktop controls"]')
        .element.contains(document.activeElement),
    ).toBe(true);
    w.unmount();
  });

  it("reconnects on its own after the connection drops", async () => {
    const { w, rfb } = await mountPanel();
    vi.useFakeTimers();
    try {
      dropSocket(1006);
      rfb.emit("disconnect", { clean: true });
      await flushPromises();
      expect(w.get('[data-test="desktop-notice"]').text()).toContain(
        "Reconnecting in",
      );
      expect(w.get('[data-testid="desktop-status"]').text()).toContain(
        "Reconnecting in",
      );

      await vi.advanceTimersByTimeAsync(1500);
      await flushPromises();
      expect(rfbs).toHaveLength(2);
      rfbs.at(-1)!.emit("connect");
      await flushPromises();
      expect(w.find('[data-test="desktop-notice"]').exists()).toBe(false);
      expect(w.get('[data-testid="desktop-status"]').text()).toContain(
        "Connected",
      );
    } finally {
      vi.useRealTimers();
      w.unmount();
    }
  });

  it("keeps counting a session's time across a second ready", async () => {
    const { w, rfb } = await mountPanel();
    const connectedAt = Date.now();
    vi.useFakeTimers();
    try {
      vi.setSystemTime(connectedAt + 60_000);
      rfb.emit("connect");
      await flushPromises();
      vi.setSystemTime(connectedAt + 125_000);
      dropSocket(1000);
      rfb.emit("disconnect", { clean: true });
      await flushPromises();
      expect(w.get('[data-test="desktop-notice"]').text()).toMatch(
        /Connected for 2m [56]s\./,
      );
    } finally {
      vi.useRealTimers();
      w.unmount();
    }
  });

  it("leaves a session the remote ended closed until the user reconnects", async () => {
    const { w, rfb } = await mountPanel();
    const connectedAt = Date.now();
    vi.useFakeTimers();
    vi.setSystemTime(connectedAt + 125_000);
    try {
      dropSocket(1000);
      rfb.emit("disconnect", { clean: true });
      await flushPromises();
      const notice = w.get('[data-test="desktop-notice"]');
      expect(notice.text()).toContain("Session ended");
      expect(notice.text()).toMatch(/Connected for 2m [56]s\./);
      await vi.advanceTimersByTimeAsync(10_000);
      expect(rfbs).toHaveLength(1);

      const button = notice
        .findAll("button")
        .find((b) => b.text().includes("Reconnect"))!;
      await button.trigger("click");
      await flushPromises();
      expect(rfbs).toHaveLength(2);
    } finally {
      vi.useRealTimers();
      w.unmount();
    }
  });

  it("retries a connection the remote drops before the first picture", async () => {
    const { w, rfb } = await mountPanel();
    vi.useFakeTimers();
    try {
      dropSocket(1006);
      rfb.emit("disconnect", { clean: true });
      await vi.advanceTimersByTimeAsync(1500);
      await flushPromises();
      expect(rfbs).toHaveLength(2);

      // The target, still booting, accepts the attempt and closes it cleanly.
      dropSocket(1000);
      rfbs.at(-1)!.emit("disconnect", { clean: true });
      await flushPromises();
      const notice = w.get('[data-test="desktop-notice"]');
      expect(notice.text()).not.toContain("Session ended");
      expect(notice.text()).toContain("Reconnecting in");
      await vi.advanceTimersByTimeAsync(5000);
      await flushPromises();
      expect(rfbs).toHaveLength(3);
    } finally {
      vi.useRealTimers();
      w.unmount();
    }
  });

  it("marks keyboard capture once and shows no rate while nothing is measured", async () => {
    const { w } = await mountPanel();
    expect(w.get('[data-testid="desktop-toolbar-dock"]').text()).not.toContain(
      "B/s",
    );
    const viewport = w.get('[role="application"]');
    expect(viewport.classes()).toContain("focus-within:outline-2");
    (viewport.element as HTMLElement).focus();
    await flushPromises();
    expect(w.find('[data-testid="desktop-capture-hint"]').exists()).toBe(true);
    expect(w.text()).toContain("Ctrl+Alt+Shift");
    w.findComponent({ name: "DesktopToolbar" }).vm.$emit("engaged", true);
    await vi.waitFor(() =>
      expect(w.find('[data-testid="desktop-capture-hint"]').exists()).toBe(
        false,
      ),
    );
    w.unmount();
  });
});
