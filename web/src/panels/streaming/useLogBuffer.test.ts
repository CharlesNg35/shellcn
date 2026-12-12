/* eslint-disable vue/one-component-per-file */
import { describe, expect, it } from "vitest";
import { defineComponent, h, KeepAlive, nextTick, ref } from "vue";
import { mount } from "@vue/test-utils";
import { useLogBuffer } from "./useLogBuffer";
import { nextAnimationFrame } from "@/test/animationFrame";

function harness(max: number) {
  let api: ReturnType<typeof useLogBuffer> | undefined;
  let flushes = 0;
  const Logs = defineComponent({
    setup() {
      api = useLogBuffer(max, () => {
        flushes += 1;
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
    expect(api().lines.value[0].search).toBe("line 4000");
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

  it("clears pending and published lines", async () => {
    const { api } = harness(10);
    api().append("a");
    api().clear();
    await nextAnimationFrame();
    expect(api().lines.value).toEqual([]);
  });
});
