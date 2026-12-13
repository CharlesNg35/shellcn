import type { Locator, Page } from "@playwright/test";
import { docker, targetContainer } from "./docker";
import { measureHeap } from "./heap";
import { probeServer } from "./server";
import { expect } from "./fixtures";

interface SocketRecord {
  sent: string;
  resize: { cols: number; rows: number } | null;
  resizes: number;
}

interface FrameSampler {
  deltas: number[];
  longTasks: number;
  blockingMs: number;
  maxLongTaskMs: number;
  stop: () => void;
}

interface Probe {
  sockets: Set<SocketRecord>;
  armed: string | null;
  keyAt: number;
  latencies: number[];
  frames?: FrameSampler;
}

declare global {
  interface Window {
    __tgProbe?: Probe;
  }
}

// Wraps the page's WebSocket so a spec can count live sockets, see each one's
// last resize control frame and the text typed into it, and time a keystroke
// to the first frame echoing it back. Closed sockets are dropped, so the probe
// itself holds nothing once a pane is gone.
export async function installGridProbe(page: Page): Promise<void> {
  await page.addInitScript(() => {
    const probe: Probe = {
      sockets: new Set(),
      armed: null,
      keyAt: 0,
      latencies: [],
    };
    window.__tgProbe = probe;
    window.addEventListener(
      "keydown",
      (event) => {
        if (probe.armed && event.key === probe.armed) {
          probe.keyAt = event.timeStamp;
        }
      },
      true,
    );
    const Native = window.WebSocket;
    class ProbedSocket extends Native {
      private record: SocketRecord = { sent: "", resize: null, resizes: 0 };
      constructor(url: string | URL, protocols?: string | string[]) {
        super(url, protocols);
        probe.sockets.add(this.record);
        this.addEventListener("close", () => probe.sockets.delete(this.record));
        this.addEventListener("message", (event: MessageEvent) => {
          const armed = probe.armed;
          if (
            !armed ||
            !probe.keyAt ||
            typeof event.data !== "string" ||
            !event.data.includes(armed)
          ) {
            return;
          }
          const keyAt = probe.keyAt;
          probe.armed = null;
          probe.keyAt = 0;
          requestAnimationFrame(() =>
            probe.latencies.push(performance.now() - keyAt),
          );
        });
      }
      send(data: Parameters<WebSocket["send"]>[0]): void {
        if (typeof data === "string") {
          if (data.startsWith("\0")) {
            try {
              const control = JSON.parse(data.slice(1)) as {
                type?: string;
                cols?: number;
                rows?: number;
              };
              if (control.type === "resize") {
                this.record.resize = {
                  cols: control.cols ?? 0,
                  rows: control.rows ?? 0,
                };
                this.record.resizes += 1;
              }
            } catch {
              /* not a control frame */
            }
          } else {
            this.record.sent = (this.record.sent + data).slice(-4000);
          }
        }
        super.send(data);
      }
    }
    window.WebSocket = ProbedSocket as typeof WebSocket;
  });
}

export async function openSockets(page: Page): Promise<number> {
  return page.evaluate(() => window.__tgProbe?.sockets.size ?? -1);
}

export async function resizeFrames(page: Page): Promise<number> {
  return page.evaluate(() =>
    [...(window.__tgProbe?.sockets ?? [])].reduce(
      (sum, s) => sum + s.resizes,
      0,
    ),
  );
}

export async function domNodes(page: Page): Promise<number> {
  return page.evaluate(() => document.getElementsByTagName("*").length);
}

export interface FrameReport {
  frames: number;
  fps: number;
  p95FrameMs: number;
  maxFrameMs: number;
  longTasks: number;
  blockingMs: number;
  maxLongTaskMs: number;
}

export async function startFrames(
  page: Page,
): Promise<() => Promise<FrameReport>> {
  const started = Date.now();
  await page.evaluate(() => {
    const probe = window.__tgProbe!;
    const s: FrameSampler = {
      deltas: [],
      longTasks: 0,
      blockingMs: 0,
      maxLongTaskMs: 0,
      stop() {},
    };
    const observer = new PerformanceObserver((list) => {
      for (const e of list.getEntries()) {
        s.longTasks += 1;
        s.blockingMs += Math.max(0, e.duration - 50);
        s.maxLongTaskMs = Math.max(s.maxLongTaskMs, e.duration);
      }
    });
    observer.observe({ type: "longtask", buffered: false });
    let last = performance.now();
    let running = true;
    const tick = (now: number) => {
      if (!running) return;
      s.deltas.push(now - last);
      last = now;
      requestAnimationFrame(tick);
    };
    requestAnimationFrame(tick);
    s.stop = () => {
      running = false;
      observer.disconnect();
    };
    probe.frames = s;
  });
  return async () => {
    const elapsed = Date.now() - started;
    const s = await page.evaluate(() => {
      const f = window.__tgProbe!.frames!;
      f.stop();
      window.__tgProbe!.frames = undefined;
      return {
        deltas: f.deltas,
        longTasks: f.longTasks,
        blockingMs: f.blockingMs,
        maxLongTaskMs: f.maxLongTaskMs,
      };
    });
    const sorted = [...s.deltas].sort((a, b) => a - b);
    const pick = (q: number) =>
      sorted.length
        ? sorted[Math.min(sorted.length - 1, Math.floor(sorted.length * q))]
        : 0;
    return {
      frames: s.deltas.length,
      fps: Math.round((s.deltas.length * 1000) / Math.max(1, elapsed)),
      p95FrameMs: Math.round(pick(0.95)),
      maxFrameMs: Math.round(sorted.at(-1) ?? 0),
      longTasks: s.longTasks,
      blockingMs: Math.round(s.blockingMs),
      maxLongTaskMs: Math.round(s.maxLongTaskMs),
    };
  };
}

// Types `samples` probe characters into the focused terminal and returns the
// keydown→echo→next-frame latency of each, in ms. The characters are upper-case
// so flood output (lower-case and digits) never matches them.
export async function inputLatency(
  page: Page,
  samples = 10,
): Promise<number[]> {
  await page.evaluate(() => (window.__tgProbe!.latencies = []));
  const letters = "QWERTYUPAS";
  for (let i = 0; i < samples; i += 1) {
    const ch = letters[i % letters.length];
    await page.evaluate((c) => {
      window.__tgProbe!.armed = c;
      window.__tgProbe!.keyAt = 0;
    }, ch);
    await page.keyboard.press(`Shift+Key${ch}`);
    await expect
      .poll(() => page.evaluate(() => window.__tgProbe!.latencies.length), {
        timeout: 10_000,
      })
      .toBe(i + 1);
  }
  const values = await page.evaluate(() => window.__tgProbe!.latencies);
  for (let i = 0; i < samples; i += 1) await page.keyboard.press("Backspace");
  return values.map((v) => Math.round(v));
}

export function median(values: number[]): number {
  const sorted = [...values].sort((a, b) => a - b);
  return sorted[Math.floor(sorted.length / 2)] ?? 0;
}

export function percentile(values: number[], q: number): number {
  const sorted = [...values].sort((a, b) => a - b);
  return (
    sorted[Math.min(sorted.length - 1, Math.floor(sorted.length * q))] ?? 0
  );
}

export async function serverGauges(): Promise<{
  ws: number;
  goroutines: number;
  rssMb: number;
}> {
  const probe = await probeServer();
  return {
    ws: probe.metrics.shellcn_ws_connections ?? Number.NaN,
    goroutines: probe.metrics.go_goroutines ?? Number.NaN,
    rssMb: Math.round(probe.rssBytes / 1048576),
  };
}

export async function heapMb(page: Page): Promise<number> {
  const { usedBytes } = await measureHeap(page);
  return Math.round((usedBytes / 1048576) * 10) / 10;
}

export interface PaneFit {
  index: number;
  pty: string;
  sent: string;
  fits: boolean;
}

// Each pane writes its PTY size to a file on the target; the size is then
// compared with the last resize the pane's socket sent and with what fits the
// pane's host element.
export async function checkPaneSizes(
  page: Page,
  panes: Locator,
  tag: string,
): Promise<PaneFit[]> {
  const count = await panes.count();
  for (let i = 0; i < count; i += 1) {
    await panes.nth(i).locator(".xterm-screen").click();
    await page.keyboard.type(`stty size > /tmp/tg-${tag}-${i}`);
    await page.keyboard.press("Enter");
  }
  await page.waitForTimeout(800);
  const files = docker(
    "exec",
    targetContainer("ssh"),
    "sh",
    "-c",
    `for f in /tmp/tg-${tag}-*; do echo "$f $(cat $f)"; rm -f $f; done`,
  );
  const pty = new Map<number, string>();
  for (const line of files.trim().split("\n")) {
    const [file, rows, cols] = line.split(" ");
    pty.set(Number(file.split("-").at(-1)), `${cols}x${rows}`);
  }
  const sent = await page.evaluate((t) => {
    const out: Record<string, string> = {};
    for (const s of window.__tgProbe?.sockets ?? []) {
      const m = s.sent.match(new RegExp(`/tmp/tg-${t}-(\\d+)`));
      if (m && s.resize) out[m[1]] = `${s.resize.cols}x${s.resize.rows}`;
    }
    return out;
  }, tag);
  const boxes = await panes.evaluateAll((els) =>
    els.map((pane) => {
      const host = pane.querySelector<HTMLElement>(".xterm-host");
      const screen = pane.querySelector<HTMLElement>(".xterm-screen");
      if (!host || !screen) return null;
      const style = getComputedStyle(host);
      return {
        w:
          host.clientWidth -
          parseFloat(style.paddingLeft) -
          parseFloat(style.paddingRight),
        h:
          host.clientHeight -
          parseFloat(style.paddingTop) -
          parseFloat(style.paddingBottom),
        sw: screen.clientWidth,
        sh: screen.clientHeight,
      };
    }),
  );
  const fits = boxes.map((box, i) => {
    const [cols, rows] = (pty.get(i) ?? "0x0").split("x").map(Number);
    if (!box || !cols || !rows) return false;
    const cellW = box.sw / cols;
    const cellH = box.sh / rows;
    // FitAddon leaves room for the scrollbar (up to ~14px) on the right.
    return (
      box.sw <= box.w + 1 &&
      box.sh <= box.h + 1 &&
      box.h - box.sh < cellH + 1 &&
      box.w - box.sw < cellW + 16
    );
  });
  return Array.from({ length: count }, (_, i) => ({
    index: i,
    pty: pty.get(i) ?? "?",
    sent: sent[String(i)] ?? "?",
    fits: fits[i] ?? false,
  }));
}
