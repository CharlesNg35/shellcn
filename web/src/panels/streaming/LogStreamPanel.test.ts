import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { enableAutoUnmount, flushPromises, mount } from "@vue/test-utils";
import LogStreamPanel from "./LogStreamPanel.vue";
import { useVirtualLayout } from "@/test/virtualLayout";
import { nextAnimationFrame } from "@/test/animationFrame";

import { ref } from "vue";

const mocks = vi.hoisted(() => ({
  frame: undefined as ((data: string) => void) | undefined,
  source: undefined as { params?: Record<string, string> } | undefined,
  reconnect: vi.fn(),
  status: undefined as { value: string } | undefined,
  closeCode: undefined as { value: number | undefined } | undefined,
  saved: [] as { name: string; text: string }[],
}));

vi.mock("@/composables/useStream", () => ({
  useStream: (
    _connectionId: string,
    source: { params?: Record<string, string> },
    _ctx: unknown,
    onFrame?: (data: string) => void,
  ) => {
    mocks.frame = onFrame;
    mocks.source = source;
    const status = ref("open");
    mocks.status = status;
    const closeCode = ref<number | undefined>();
    mocks.closeCode = closeCode;
    return {
      status,
      error: ref(null),
      closeCode,
      failureStatus: ref<number | undefined>(),
      reconnect: mocks.reconnect,
    };
  },
}));

vi.mock("./logview/logDownload", async (importOriginal) => {
  const actual = await importOriginal<typeof import("./logview/logDownload")>();
  return {
    ...actual,
    saveText: (text: string, name: string) => mocks.saved.push({ name, text }),
  };
});

const VIEW_HEIGHT = 180;
useVirtualLayout("log-viewport", VIEW_HEIGHT);

enableAutoUnmount(afterEach);
beforeEach(() => {
  mocks.reconnect.mockReset();
  mocks.saved = [];
  localStorage.clear();
});

function mountPanel(config: Record<string, unknown> = {}) {
  return mount(LogStreamPanel, {
    props: {
      connectionId: "c1",
      source: {
        routeId: "docker.container.logs",
        method: "WS",
        params: { id: "abc", tail: "200" },
      },
      config,
      resource: { kind: "container", name: "web-1", uid: "abc" },
    },
    attachTo: document.body,
  });
}

async function send(frame: string): Promise<void> {
  mocks.frame?.(frame);
  await nextAnimationFrame();
  await flushPromises();
}

describe("LogStreamPanel", () => {
  async function endStream(code = 1000): Promise<void> {
    vi.useFakeTimers({ toFake: ["setTimeout"] });
    try {
      mocks.closeCode!.value = code;
      mocks.status!.value = "closed";
      await flushPromises();
      await vi.advanceTimersByTimeAsync(60_000);
    } finally {
      vi.useRealTimers();
    }
    mocks.closeCode!.value = undefined;
    mocks.status!.value = "open";
    await flushPromises();
  }

  function shown(w: ReturnType<typeof mountPanel>): string[] {
    return w
      .findAll('[data-test="log-text"], [data-test="log-system"]')
      .map((n) => n.text().replace(/\s+/g, " ").trim());
  }

  it("resumes an ended follow stream from the last timestamp without repeating lines", async () => {
    const w = mountPanel({ since: true, tail: true });
    await send(
      "2026-12-12T10:00:05.000000000Z INFO first\n2026-12-12T10:00:05.123456789Z INFO last\n",
    );
    await endStream();
    expect(mocks.reconnect).toHaveBeenCalledTimes(1);
    expect(mocks.source?.params).toMatchObject({
      since: "2026-12-12T10:00:05.123456789Z",
      tail: "10000",
    });

    await send("2026-12-12T10:00:05.123456789Z INFO last\n");
    expect(shown(w)).toEqual(["INFO first", "INFO last"]);
    await send("2026-12-12T10:00:06Z INFO next\n");
    expect(shown(w)).toEqual([
      "INFO first",
      "INFO last",
      "──stream resumed──",
      "INFO next",
    ]);
    expect(
      w.find('[data-test="log-system"] [data-test="log-source"]').exists(),
    ).toBe(false);
  });

  function statusLabel(): string | undefined {
    return document.body
      .querySelector('[data-test="stream-status-label"]')
      ?.textContent?.trim();
  }

  it("waits for an exited source to restart, then says the log ended", async () => {
    const w = mountPanel({ since: true, tail: true });
    await send("2026-12-12T10:00:05Z INFO bye\n");
    await endStream();
    expect(mocks.reconnect).toHaveBeenCalledTimes(1);
    await send("2026-12-12T10:00:05Z INFO bye\n");
    vi.useFakeTimers({ toFake: ["setTimeout"] });
    try {
      mocks.closeCode!.value = 1000;
      mocks.status!.value = "closed";
      await flushPromises();
      expect(statusLabel()).toBe(
        "Log ended — waiting for the source to restart",
      );
      expect(w.text()).toContain("Reconnect now");
      await vi.advanceTimersByTimeAsync(60_000);
    } finally {
      vi.useRealTimers();
    }
    mocks.status!.value = "open";
    await flushPromises();
    for (let i = 0; i < 12; i += 1) await endStream();
    expect(mocks.reconnect).toHaveBeenCalledTimes(10);
    expect(statusLabel()).toBe("Log ended");
    expect(shown(w)).toEqual(["INFO bye"]);
  });

  it("follows a source that restarts while it is being waited on", async () => {
    const w = mountPanel({ since: true, tail: true });
    await send("2026-12-12T10:00:05Z INFO run 1\n");
    await endStream();
    await endStream();
    expect(statusLabel()).toBe("Log ended — waiting for the source to restart");
    await send(
      "2026-12-12T10:00:05Z INFO run 1\n2026-12-12T10:00:20Z INFO run 2\n",
    );
    expect(statusLabel()).toBeUndefined();
    expect(shown(w)).toEqual([
      "INFO run 1",
      "──stream resumed──",
      "INFO run 2",
    ]);
  });

  it("does not auto-resume a backlog it cannot resume without repeats; Reconnect reloads it", async () => {
    const w = mountPanel({ tail: true });
    await send("no timestamp here\n");
    await endStream();
    expect(mocks.reconnect).not.toHaveBeenCalled();
    expect(statusLabel()).toBe("Log ended");
    await w
      .findAll("button")
      .find((b) => b.text() === "Reconnect")!
      .trigger("click");
    await flushPromises();
    expect(mocks.reconnect).toHaveBeenCalledTimes(1);
    expect(shown(w)).toEqual([]);
  });

  it("does not filter a resumed live feed that has no `since`", async () => {
    const w = mountPanel();
    await send("2026-12-12T10:00:05Z INFO before failover\n");
    await endStream(1006);
    expect(mocks.reconnect).toHaveBeenCalledTimes(1);
    expect(mocks.source?.params?.since).toBeUndefined();
    await send("2026-12-12T10:00:04Z INFO replica clock is behind\n");
    expect(shown(w)).toEqual([
      "INFO before failover",
      "──stream resumed──",
      "INFO replica clock is behind",
    ]);
  });

  it("a completed job whose every open repeats a notice stops polling and shows the notice once", async () => {
    const text =
      "Showing 10 pods of jobs/batch — more matched; open a single pod for its full logs.";
    // As a plain line it is shown each time but never counts as news; as a
    // typed notice it is shown once.
    for (const [notice, copies] of [
      [text, 11],
      [`\u001e${text}`, 1],
    ] as const) {
      mocks.reconnect.mockReset();
      const w = mountPanel({ since: true, tail: true });
      const replay = `${notice}\n[p1/c] 2026-12-12T10:00:05Z INFO done\n`;
      await send(replay);
      for (let i = 0; i < 40; i += 1) {
        await endStream();
        await send(replay);
      }
      expect(
        mocks.reconnect.mock.calls.length,
        `reconnects with ${copies === 1 ? "a typed" : "a plain"} notice`,
      ).toBeLessThanOrEqual(10);
      expect(statusLabel()).toBe("Log ended");
      expect(
        shown(w).filter((t) => t.includes("Showing 10 pods")),
      ).toHaveLength(copies);
      w.unmount();
    }
  });

  it("a workload scaled to zero stops polling instead of reconnecting every second", async () => {
    const w = mountPanel({ since: true, tail: true });
    await send("[p1/c] 2026-12-12T10:00:05Z INFO running\n");
    for (let i = 0; i < 40; i += 1) {
      await endStream();
      await send("\u001eNo pods found for deployment/web.\n");
    }
    expect(mocks.reconnect.mock.calls.length).toBeLessThanOrEqual(10);
    expect(statusLabel()).toBe("Log ended");
    expect(shown(w)).toEqual([
      "INFO running",
      "──No pods found for deployment/web.──",
    ]);
  });

  it("waits for a stopped source that has not logged anything yet", async () => {
    mountPanel({ since: true, tail: true });
    await endStream();
    expect(statusLabel()).toBe("Log ended — waiting for the source to restart");
    expect(mocks.reconnect).toHaveBeenCalledTimes(1);
  });

  it("does not retry a stream the server refused", async () => {
    mountPanel({ since: true, tail: true });
    await send("2026-12-12T10:00:05Z INFO x\n");
    await endStream(4404);
    expect(mocks.reconnect).not.toHaveBeenCalled();
  });

  it("shows a huge line cut, with the whole line one click away", async () => {
    const w = mountPanel();
    await send(`${"z".repeat(20_000)}\n`);
    const expand = w.get('[data-test="log-expand"]');
    expect(expand.text()).toContain("3,616 more characters");
    await expand.trigger("click");
    await flushPromises();
    const full = document.body.querySelector('[data-test="log-full-line"]');
    expect(full?.textContent).toHaveLength(20_000);
  });

  it("renders batched lines with level, timestamp and ANSI colors", async () => {
    const w = mountPanel();
    await send(
      "2026-12-12T10:00:00Z \u001b[31mERROR\u001b[0m disk full\n2026-12-12T10:00:01Z INFO ok\n",
    );
    const rows = w.findAll('[data-test="log-line"]');
    expect(rows).toHaveLength(2);
    expect(rows[0].find("[data-level]").attributes("data-level")).toBe("error");
    expect(rows[0].find('[data-test="log-time"]').exists()).toBe(true);
    expect(
      rows[0].find('[data-test="log-text"] span.text-red-600').text(),
    ).toBe("ERROR");
    expect(w.get('[data-test="log-count"]').text()).toBe("2 lines");

    await w.get('[data-test="log-timestamps"]').trigger("click");
    expect(w.find('[data-test="log-time"]').exists()).toBe(false);
  });

  it("filters with a count and highlights matches", async () => {
    const w = mountPanel();
    await send("alpha one\nbeta two\nalpha three\n");
    await w.get('[data-test="log-filter"]').setValue("ALPHA");
    await flushPromises();
    expect(w.get('[data-test="log-count"]').text()).toBe("2 of 3 lines");
    expect(w.findAll("mark").map((m) => m.text())).toEqual(["alpha", "alpha"]);

    await w.get('[data-test="log-regex"]').trigger("click");
    await w.get('[data-test="log-filter"]').setValue("(");
    await flushPromises();
    expect(w.get('[data-test="log-count"]').text()).toMatch(
      /invalid|unterminated/i,
    );
  });

  it("pauses following on scroll-up and offers a jump with the new line count", async () => {
    const w = mountPanel();
    await send(Array.from({ length: 50 }, (_, i) => `line ${i}`).join("\n"));
    const viewport = w.get('[data-test="log-viewport"]');
    const el = viewport.element as HTMLElement;
    Object.defineProperty(el, "scrollHeight", {
      configurable: true,
      value: 900,
    });
    Object.defineProperty(el, "clientHeight", {
      configurable: true,
      value: VIEW_HEIGHT,
    });
    el.scrollTop = 720;
    await viewport.trigger("scroll");
    await viewport.trigger("wheel", { deltaY: -100 });
    el.scrollTop = 300;
    await viewport.trigger("scroll");
    expect(w.get('[data-test="log-follow"]').text()).toContain("Paused");

    await send("new a\nnew b\nnew c");
    const jump = w.get('[data-test="log-jump-latest"]');
    expect(jump.text()).toContain("3 new lines");
    expect(w.text()).not.toContain("new a");

    await jump.trigger("click");
    await flushPromises();
    expect(w.get('[data-test="log-follow"]').text()).toContain("Following");
    expect(el.scrollTop).toBe(900);
    await viewport.trigger("scroll");
    expect(w.text()).toContain("new c");
  });

  it("downloads all or only the filtered lines under the resource name", async () => {
    const w = mountPanel();
    await send("keep 1\ndrop\nkeep 2\n");
    await w.get('[data-test="log-filter"]').setValue("keep");
    await flushPromises();
    await w.get('[data-test="log-download"]').trigger("click");
    await flushPromises();
    const items = document.querySelectorAll<HTMLElement>('[role="menuitem"]');
    expect(items).toHaveLength(2);
    (
      items[1].querySelector<HTMLElement>('[data-pc-section="itemcontent"]') ??
      items[1]
    ).click();
    await flushPromises();
    expect(mocks.saved).toHaveLength(1);
    expect(mocks.saved[0].name).toMatch(/^web-1-\d{8}-\d{6}\.log$/);
    expect(mocks.saved[0].text).toBe("keep 1\nkeep 2\n");
  });

  it("re-streams with the chosen since and tail when the source supports them", async () => {
    const w = mountPanel({ since: true, tail: true });
    await send("old line");
    expect(w.find('[data-test="log-since"]').exists()).toBe(true);
    const vm = w.findComponent({ name: "LogRangePicker" });
    vm.vm.$emit("update:since", "15m");
    vm.vm.$emit("update:tail", "all");
    vm.vm.$emit("change");
    await flushPromises();
    expect(mocks.source?.params).toMatchObject({
      id: "abc",
      since: "15m",
      tail: "all",
    });
    expect(mocks.reconnect).toHaveBeenCalledTimes(1);
    expect(w.findAll('[data-test="log-line"]')).toHaveLength(0);
  });

  it("hides range pickers the source does not support", () => {
    const w = mountPanel();
    expect(w.find('[data-test="log-since"]').exists()).toBe(false);
    expect(w.find('[data-test="log-tail"]').exists()).toBe(false);
  });

  it("keeps up with 10k lines a second without rendering every line", async () => {
    const w = mountPanel();
    const batch = Array.from(
      { length: 500 },
      (_, i) =>
        `2026-12-12T10:00:00.${String(i).padStart(3, "0")}Z INFO request ${i} done`,
    ).join("\n");
    const started = performance.now();
    for (let i = 0; i < 20; i += 1) mocks.frame?.(`${batch}\n`);
    const parsed = performance.now() - started;
    await nextAnimationFrame();
    await flushPromises();
    expect(parsed).toBeLessThan(500);
    expect(w.get('[data-test="log-count"]').text()).toBe("10,000 lines");
    expect(w.findAll('[data-test="log-line"]').length).toBeLessThan(60);
  });
});
