<script setup lang="ts">
import { ref, shallowRef, watch } from "vue";
import { closeScope } from "@/stores/closeGuards";
import type { Action, PanelType, Tab as TabDef } from "@/types/projection";
import PanelHost from "../core/PanelHost.vue";
import type { PanelEmits } from "../core/types";
import LiveKeepAlive from "../core/LiveKeepAlive";
import { dockTarget } from "./paneDrag";

const props = defineProps<{
  connectionId: string;
  connectionName: string;
  tabs: TabDef[];
  // Selector of the workspace's tab panel.
  mainTarget: string;
  mainActive?: string;
  sideTabs: Set<string>;
  sideActive?: string;
  actions: Action[];
  panelOf: (tab: TabDef) => PanelType;
  configOf: (tab: TabDef) => Record<string, unknown>;
  // Panels that can rebuild from the server; only the last few shown stay
  // mounted while hidden.
  rebuildable: (cacheKey: string) => boolean;
}>();
const emit = defineEmits<Pick<PanelEmits, "actionDone">>();

const MAX_HIDDEN_REBUILDABLE = 3;
const recent = ref<string[]>([]);

// The side pane is created by another component's render in the same flush,
// and a Teleport looks a changed target up at once, so placement follows the
// props only after that flush has put every pane on the page.
const placedInSide = shallowRef(new Set<string>());
watch(
  () => props.sideTabs,
  (tabs) => (placedInSide.value = new Set(tabs)),
  { flush: "post", immediate: true },
);

const cacheKey = (tab: TabDef) => `${props.connectionId}:${tab.key}`;
const inSide = (tab: TabDef) => placedInSide.value.has(tab.key);
const shown = (tab: TabDef) =>
  inSide(tab) ? props.sideActive === tab.key : props.mainActive === tab.key;

watch(
  () => props.tabs.filter(shown).map(cacheKey),
  (keys) => {
    recent.value = [...keys, ...recent.value.filter((k) => !keys.includes(k))];
  },
  { immediate: true },
);

function kept(tab: TabDef): boolean {
  const key = cacheKey(tab);
  if (shown(tab) || !props.rebuildable(key)) return true;
  const hidden = recent.value.filter(
    (k) =>
      props.rebuildable(k) &&
      !props.tabs.some((t) => cacheKey(t) === k && shown(t)),
  );
  const at = hidden.indexOf(key);
  return at >= 0 && at < MAX_HIDDEN_REBUILDABLE;
}
</script>

<!-- Each workspace tab renders once and is teleported to the workspace or to
     the side pane, so moving it keeps its session: an SSH terminal moved to
     the side is the same shell. Must come after both targets in the parent. -->
<template>
  <Teleport
    v-for="tab in tabs"
    :key="tab.key"
    :to="inSide(tab) ? dockTarget(connectionId, 'side') : mainTarget"
    defer
  >
    <LiveKeepAlive
      :active-key="shown(tab) ? cacheKey(tab) : null"
      :keys="kept(tab) ? [cacheKey(tab)] : []"
    >
      <PanelHost
        v-if="shown(tab)"
        :key="cacheKey(tab)"
        :close-scope="closeScope('tab', connectionId, tab.key)"
        :title="`${connectionName} · ${tab.label}`"
        :panel="panelOf(tab)"
        :connection-id="connectionId"
        :source="tab.source"
        :config="configOf(tab)"
        :actions="actions"
        @action-done="(a, r) => emit('actionDone', a, r)"
      />
    </LiveKeepAlive>
  </Teleport>
</template>
