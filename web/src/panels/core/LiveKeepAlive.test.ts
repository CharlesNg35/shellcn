/* eslint-disable vue/one-component-per-file */
import { describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
import {
  defineComponent,
  h,
  nextTick,
  onActivated,
  onDeactivated,
  onMounted,
  onUnmounted,
  ref,
} from "vue";
import LiveKeepAlive from "./LiveKeepAlive";

function harness() {
  const log: string[] = [];
  const Item = defineComponent({
    props: {
      id: { type: String, required: true },
      label: { type: String, default: undefined },
    },
    setup(props) {
      onMounted(() => log.push(`mount:${props.id}`));
      onUnmounted(() => log.push(`unmount:${props.id}`));
      onActivated(() => log.push(`activate:${props.id}`));
      onDeactivated(() => log.push(`deactivate:${props.id}`));
      return () => h("p", { "data-id": props.id }, props.label ?? props.id);
    },
  });
  const keys = ref(["a", "b"]);
  const active = ref<string | null>("a");
  const labels = ref<Record<string, string>>({ a: "A", b: "B", c: "C" });
  const wrapper = mount(
    defineComponent({
      setup() {
        return () =>
          h(
            LiveKeepAlive,
            { activeKey: active.value, keys: keys.value },
            {
              default: () =>
                active.value
                  ? h(Item, {
                      key: active.value,
                      id: active.value,
                      label: labels.value[active.value],
                    })
                  : null,
            },
          );
      },
    }),
  );
  return { wrapper, log, keys, active, labels };
}

describe("LiveKeepAlive", () => {
  it("keeps hidden items mounted and restores them without remounting", async () => {
    const { wrapper, log, active } = harness();
    active.value = "b";
    await nextTick();
    active.value = "a";
    await nextTick();
    expect(log.filter((e) => e.startsWith("mount"))).toEqual([
      "mount:a",
      "mount:b",
    ]);
    expect(log).toContain("deactivate:a");
    expect(log.filter((e) => e.startsWith("unmount"))).toEqual([]);
    expect(wrapper.text()).toBe("A");
  });

  it("destroys an item as soon as its key is closed and reopens it fresh", async () => {
    const { log, active, keys } = harness();
    active.value = "b";
    await nextTick();
    keys.value = ["b"];
    await nextTick();
    await nextTick();
    expect(log).toContain("unmount:a");

    keys.value = ["b", "a"];
    active.value = "a";
    await nextTick();
    expect(log.filter((e) => e === "mount:a")).toHaveLength(2);
  });

  it("does not render other items into a hidden one", async () => {
    const { wrapper, active, labels } = harness();
    active.value = "b";
    await nextTick();
    labels.value = { ...labels.value, a: "A2", b: "B2" };
    await nextTick();
    expect(wrapper.text()).toBe("B2");
    active.value = "a";
    await nextTick();
    expect(wrapper.text()).toBe("A2");
  });

  it("renders an active key outside keys without caching it", async () => {
    const { log, active, keys } = harness();
    keys.value = ["b"];
    active.value = "c";
    await nextTick();
    active.value = "b";
    await nextTick();
    await nextTick();
    expect(log).toContain("mount:c");
    expect(log).toContain("unmount:c");
  });
});
