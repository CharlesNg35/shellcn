/* eslint-disable vue/one-component-per-file */
import { describe, expect, it } from "vitest";
import { defineComponent, h, KeepAlive, nextTick, ref } from "vue";
import { mount } from "@vue/test-utils";
import { useLogBuffer } from "./useLogBuffer";
import { nextAnimationFrame } from "@/test/animationFrame";

function harness(max: number, maxBytes?: number) {
  let api: ReturnType<typeof useLogBuffer> | undefined;
  let flushes = 0;
  const Logs = defineComponent({
    setup() {
      api = useLogBuffer(max, {
        maxBytes,
        onFlush: () => {
          flushes += 1;
        },
      });
      return () => h("pre", api!.lines.value.map((l) => l.text).join("|"));
    },
  });
  const show = ref(true);
  const Other = defineComponent({ render: () => h("p", "other") });
  const w = mount(
    defineComponent({
      setup: () => () =>
        h(KeepAlive, null, { default: () => h(show.value ? Logs : Other) }),
    }),
  );
  return { w, show, api: () => api!, flushes: () => flushes };
}

describe("useLogBuffer", () => {
  it("publishes a burst of lines in one flush per animation frame", async () => {
    const { api, flushes } = harness(1000);
    for (let i = 0; i < 5000; i += 1) api().append(`line ${i}`);
    expect(api().lines.value).toHaveLength(0);
    await nextAnimationFrame();
    expect(flushes()).toBe(1);
    expect(api().lines.value).toHaveLength(1000);
    expect(api().lines.value[0].text).toBe("line 4000");
  });

  it("renders nothing while hidden and catches up once shown", async () => {
    const { api, flushes, show } = harness(3);
    show.value = false;
    await nextTick();
    for (let i = 0; i < 10; i += 1) api().append(`l${i}`);
    await nextAnimationFrame();
    await nextAnimationFrame();
    expect(flushes()).toBe(0);

    show.value = true;
    await nextTick();
    await nextAnimationFrame();
    expect(flushes()).toBe(1);
    expect(api().lines.value.map((l) => l.text)).toEqual(["l7", "l8", "l9"]);
  });

  it("splits a batched frame into whole lines and parses each once", async () => {
    const { api, flushes } = harness(10);
    api().append(
      "2026-12-12T10:00:00.123456789Z ERROR boom\r\n[web] 2026-12-12T10:00:01Z \u001b[32mok\u001b[0m\n",
    );
    await nextAnimationFrame();
    expect(flushes()).toBe(1);
    const [first, second] = api().lines.value;
    expect(api().lines.value).toHaveLength(2);
    expect(first).toMatchObject({
      text: "ERROR boom",
      level: "error",
      ts: Date.parse("2026-12-12T10:00:00.123Z"),
    });
    expect(second).toMatchObject({ source: "web", text: "ok", ansi: true });
    expect(second.id).toBeGreaterThan(first.id);
  });

  it("caps a single huge frame to the newest lines", async () => {
    const { api } = harness(100);
    api().append(Array.from({ length: 5000 }, (_, i) => `l${i}`).join("\n"));
    await nextAnimationFrame();
    expect(api().lines.value).toHaveLength(100);
    expect(api().lines.value.at(-1)?.text).toBe("l4999");
  });

  it("evicts the oldest lines once the retained text passes the byte budget", async () => {
    const { api } = harness(1000, 64 * 1024);
    const big = "x".repeat(4000);
    for (let i = 0; i < 40; i += 1) api().append(`${i} ${big}`);
    await nextAnimationFrame();
    const kept = api().lines.value;
    expect(kept.length).toBeLessThan(10);
    expect(kept.length).toBeGreaterThan(0);
    expect(kept.at(-1)?.text.startsWith("39 ")).toBe(true);
    expect(api().snapshot()).toHaveLength(kept.length);
  });

  it("keeps viewer notices apart from parsed lines", async () => {
    const { api } = harness(10);
    api().append("[a] 2026-12-12T10:00:00Z x");
    api().appendSystem("stream resumed");
    await nextAnimationFrame();
    const notice = api().lines.value[1];
    expect(notice).toMatchObject({ text: "stream resumed", system: true });
    expect(notice.source).toBeUndefined();
  });

  it("clears pending and published lines", async () => {
    const { api } = harness(10);
    api().append("a");
    api().clear();
    await nextAnimationFrame();
    expect(api().lines.value).toEqual([]);
  });
});
