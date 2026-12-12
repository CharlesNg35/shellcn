// Each cached key needs its own named host component so KeepAlive `include` can prune it.
/* eslint-disable vue/one-component-per-file */
import {
  KeepAlive,
  defineComponent,
  h,
  markRaw,
  type Component,
  type PropType,
  type VNodeChild,
} from "vue";

let sequence = 0;

function createSlotHost(name: string): Component {
  return markRaw(
    defineComponent({
      name,
      props: {
        content: {
          type: null as unknown as PropType<VNodeChild>,
          required: true,
        },
      },
      setup(props) {
        return () => props.content;
      },
    }),
  );
}

// KeepAlive keyed by item instead of by LRU size: every key in `keys` stays
// mounted (hidden panels keep their live sessions), and a key that leaves
// `keys` is pruned from the cache at once, so closing a tab destroys its panel
// and reopening it starts fresh. The default slot renders the active item; an
// active key that is not in `keys` is rendered without being cached.
export default defineComponent({
  name: "LiveKeepAlive",
  props: {
    activeKey: { type: String as PropType<string | null>, default: null },
    keys: { type: Array as PropType<string[]>, required: true },
  },
  setup(props, { slots }) {
    const hosts = new Map<string, { name: string; component: Component }>();

    function hostFor(key: string): Component {
      let host = hosts.get(key);
      if (!host) {
        sequence += 1;
        const name = `LiveKeepAliveItem${sequence}`;
        host = { name, component: createSlotHost(name) };
        hosts.set(key, host);
      }
      return host.component;
    }

    return () => {
      const live = new Set(props.keys);
      for (const key of [...hosts.keys()]) {
        if (!live.has(key) && key !== props.activeKey) hosts.delete(key);
      }
      const active = props.activeKey;
      const content = active !== null ? slots.default?.() : undefined;
      const child =
        active !== null && content
          ? h(hostFor(active), { key: active, content })
          : null;
      const include = [...hosts.entries()]
        .filter(([key]) => live.has(key))
        .map(([, host]) => host.name);
      return h(
        KeepAlive,
        { include },
        child ? { default: () => child } : undefined,
      );
    };
  },
});
