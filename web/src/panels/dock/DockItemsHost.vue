<script setup lang="ts">
import { computed } from "vue";
import { useDockStore, type DockItem } from "@/stores/dock";
import { closeScope } from "@/stores/closeGuards";
import type { Action } from "@/types/projection";
import PanelHost from "../core/PanelHost.vue";
import LiveKeepAlive from "../core/LiveKeepAlive";
import DockHeldNotice from "./DockHeldNotice.vue";
import { dockTarget } from "./paneDrag";
import { useDockLayout } from "./useDockLayout";

const props = defineProps<{ connectionId: string; actions?: Action[] }>();
const dock = useDockStore();
const layout = useDockLayout(() => props.connectionId);
// Workspace tabs in the side pane are rendered by the workspace itself.
const items = computed(() =>
  dock.state(props.connectionId).items.filter((i) => !i.tabKey),
);

function pane(item: DockItem) {
  return layout.paneOf(item) ?? "bottom";
}

function shown(item: DockItem): boolean {
  return layout.activeId(pane(item)) === item.id;
}
</script>

<!-- Each item renders once and is teleported into its pane, so moving it
     between the bottom dock and the side pane moves its DOM instead of
     remounting it: a terminal keeps its session. Must come after both pane
     targets in the parent, since a changed target is looked up at once. -->
<template>
  <Teleport
    v-for="item in items"
    :key="item.id"
    :to="dockTarget(connectionId, pane(item))"
    defer
  >
    <LiveKeepAlive
      :active-key="shown(item) ? item.id : null"
      :keys="item.held ? [] : [item.id]"
    >
      <DockHeldNotice
        v-if="shown(item) && item.held"
        :key="`held:${item.id}`"
        :item="item"
        @resume="dock.resume(connectionId, item.id)"
        @close="dock.close(connectionId, item.id)"
      />
      <PanelHost
        v-else-if="shown(item)"
        :key="item.id"
        :title="item.title"
        :pinned="Boolean(item.pinned)"
        :close-scope="closeScope('dock', connectionId, item.id)"
        :panel="item.panel"
        :connection-id="connectionId"
        :source="item.source"
        :config="item.config"
        :resource="item.resource"
        :record="item.record"
        :actions="props.actions ?? []"
      />
    </LiveKeepAlive>
  </Teleport>
</template>
