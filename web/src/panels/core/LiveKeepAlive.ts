// Each cached key needs its own named host component so KeepAlive `include` can prune it.
/* eslint-disable vue/one-component-per-file */
import {
  KeepAlive,
  defineComponent,
  h,
  markRaw,
  nextTick,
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

// KeepAlive keyed by item: every key in `keys` stays mounted (hidden panels
// keep their live sessions), and a key that leaves `keys` is pruned from the
// cache at once, so closing a tab destroys its panel and reopening it starts
// fresh. Keys that `disposable` accepts (panels that can rebuild their state
// from the server) are kept only while among the `maxDisposable` most recently
// shown, so visiting many such tabs does not keep them all in memory. The
// default slot renders the active item; an active key that is not in `keys`
// is rendered without being cached.
//
// Other keys hold client state (a terminal, a desktop, an open transaction,
// unsaved edits) and are never unmounted while their tab is open. `maxStateful`
// is a soft budget for them: when more than that many are hidden, `limit` is
// emitted once (and again only after the count has dropped back under it), so
// the user can be told to close what they no longer need.
export default defineComponent({
  name: "LiveKeepAlive",
  props: {
    activeKey: { type: String as PropType<string | null>, default: null },
    keys: { type: Array as PropType<string[]>, required: true },
    disposable: {
      type: Function as PropType<(key: string) => boolean>,
      default: undefined,
    },
    maxDisposable: { type: Number, default: 3 },
    maxStateful: { type: Number, default: Number.POSITIVE_INFINITY },
  },
  emits: {
    limit: (count: number) => typeof count === "number",
  },
  setup(props, { slots, emit }) {
    const hosts = new Map<string, { name: string; component: Component }>();
    let recent: string[] = [];

    function touch(key: string | null): void {
      if (key === null || recent[0] === key) return;
      recent = [key, ...recent.filter((k) => k !== key)];
    }

    let overBudget = false;

    function kept(key: string): boolean {
      if (key === props.activeKey || !props.disposable?.(key)) return true;
      const hidden = recent.filter(
        (k) => k !== props.activeKey && props.disposable?.(k),
      );
      const at = hidden.indexOf(key);
      return at >= 0 && at < props.maxDisposable;
    }

    function checkBudget(): void {
      const stateful = recent.filter(
        (k) => k !== props.activeKey && hosts.has(k) && !props.disposable?.(k),
      ).length;
      if (stateful > props.maxStateful && !overBudget) {
        overBudget = true;
        void nextTick(() => emit("limit", stateful));
      } else if (stateful <= props.maxStateful) {
        overBudget = false;
      }
    }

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
      touch(props.activeKey);
      const live = new Set(props.keys);
      recent = recent.filter((k) => live.has(k) || k === props.activeKey);
      for (const key of [...hosts.keys()]) {
        if (key === props.activeKey) continue;
        if (!live.has(key) || !kept(key)) hosts.delete(key);
      }
      const active = props.activeKey;
      const content = active !== null ? slots.default?.() : undefined;
      const child =
        active !== null && content
          ? h(hostFor(active), { key: active, content })
          : null;
      if (Number.isFinite(props.maxStateful)) checkBudget();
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
