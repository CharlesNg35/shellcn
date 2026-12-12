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
    return {
      status,
      error: ref(null),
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
  it("resumes an ended follow stream from the last timestamp with a bounded tail", async () => {
    const w = mountPanel({ since: true, tail: true });
    await send("2026-12-12T10:00:05.123456789Z INFO last\n");
    vi.useFakeTimers({ toFake: ["setTimeout"] });
    try {
      mocks.status!.value = "closed";
      await flushPromises();
      await vi.advanceTimersByTimeAsync(1000);
    } finally {
      vi.useRealTimers();
    }
    expect(mocks.reconnect).toHaveBeenCalledTimes(1);
    expect(mocks.source?.params).toMatchObject({
      since: "2026-12-12T10:00:05.123456789Z",
      tail: "10000",
    });
    await nextAnimationFrame();
    await flushPromises();
    expect(w.text()).toContain("stream ended, resumed");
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
