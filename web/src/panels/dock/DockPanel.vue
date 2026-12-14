<script setup lang="ts">
import { computed, onBeforeUnmount, useTemplateRef } from "vue";
import Button from "primevue/button";
import { useDockStore } from "@/stores/dock";
import AppIcon from "@/components/AppIcon.vue";
import DockTabStrip from "./DockTabStrip.vue";
import { useDockPane } from "./useDockPane";
import { useDockLayout } from "./useDockLayout";

const props = defineProps<{ connectionId: string }>();
const dock = useDockStore();
const state = computed(() => dock.state(props.connectionId));
const pane = useTemplateRef<HTMLElement>("pane");
useDockPane(() => props.connectionId, "bottom", pane);
const layout = useDockLayout(() => props.connectionId);

let startY = 0;
let startHeight = 0;
let capture: { el: HTMLElement; pointerId: number } | null = null;

function onResizeMove(e: PointerEvent): void {
  dock.setHeight(props.connectionId, startHeight + (startY - e.clientY));
}
function onResizeEnd(): void {
  if (capture?.el.hasPointerCapture?.(capture.pointerId)) {
    capture.el.releasePointerCapture(capture.pointerId);
  }
  capture = null;
  window.removeEventListener("pointermove", onResizeMove);
  window.removeEventListener("pointerup", onResizeEnd);
}
function onResizeStart(e: PointerEvent): void {
  startY = e.clientY;
  startHeight = state.value.height;
  const el = e.currentTarget as HTMLElement | null;
  if (el?.setPointerCapture) {
    el.setPointerCapture(e.pointerId);
    capture = { el, pointerId: e.pointerId };
  }
  window.addEventListener("pointermove", onResizeMove);
  window.addEventListener("pointerup", onResizeEnd);
}

onBeforeUnmount(onResizeEnd);
</script>

<template>
  <div
    ref="pane"
    data-bottom-dock
    tabindex="-1"
    data-test="dock-bottom"
    class="flex max-h-[70%] shrink-0 flex-col border-t border-surface-200 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-primary-500/60 dark:border-surface-800"
    :style="state.collapsed ? undefined : { height: state.height + 'px' }"
  >
    <div
      v-if="!state.collapsed"
      class="-my-1 box-content h-1 shrink-0 cursor-row-resize bg-clip-content py-1 transition-colors hover:bg-primary-500/40 focus-visible:bg-primary-500/50 focus-visible:outline-none"
      role="separator"
      aria-orientation="horizontal"
      aria-label="Resize dock"
      tabindex="0"
      :aria-valuenow="state.height"
      aria-valuemin="120"
      aria-valuemax="800"
      @pointerdown="onResizeStart"
      @keydown.up.prevent="dock.setHeight(connectionId, state.height + 16)"
      @keydown.down.prevent="dock.setHeight(connectionId, state.height - 16)"
    />
    <DockTabStrip :connection-id="connectionId" group="bottom">
      <template #end="{ activeId }">
        <Button
          v-if="activeId && layout.canSplit.value"
          type="button"
          text
          rounded
          severity="secondary"
          size="small"
          class="shrink-0"
          aria-label="Open to the side"
          title="Open to the side"
          data-test="dock-to-side"
          @click="dock.move(connectionId, activeId, 'side')"
        >
          <AppIcon :icon="{ type: 'lucide', value: 'columns-2' }" :size="14" />
        </Button>
        <Button
          type="button"
          text
          rounded
          severity="secondary"
          size="small"
          class="shrink-0"
          :aria-label="state.collapsed ? 'Expand dock' : 'Collapse dock'"
          @click="dock.toggleCollapsed(connectionId)"
        >
          <AppIcon
            :icon="{
              type: 'lucide',
              value: state.collapsed ? 'chevron-up' : 'chevron-down',
            }"
            :size="14"
          />
        </Button>
      </template>
    </DockTabStrip>
    <div
      v-show="!state.collapsed"
      data-dock-pane="bottom"
      :data-connection="connectionId"
      class="min-h-0 flex-1 overflow-hidden"
    />
  </div>
</template>
