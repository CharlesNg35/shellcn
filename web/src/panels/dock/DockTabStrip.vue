<script setup lang="ts">
import { computed, ref } from "vue";
import Button from "primevue/button";
import { useDockStore, type DockGroup } from "@/stores/dock";
import { closeScope } from "@/stores/closeGuards";
import AppIcon from "@/components/AppIcon.vue";
import TabPinButton from "../core/TabPinButton.vue";
import { useCloseConfirm } from "../core/closeGuard";
import { endPaneDrag, paneDrag, startPaneDrag } from "./paneDrag";
import { useDockLayout } from "./useDockLayout";
import { focusAfterMove } from "./paneFocus";

const props = defineProps<{ connectionId: string; group: DockGroup }>();
const dock = useDockStore();
const confirmClose = useCloseConfirm();
const layout = useDockLayout(() => props.connectionId);
const items = computed(() => layout.items(props.group));
const activeId = computed(() => layout.activeId(props.group));
const dropping = ref(false);

const accepts = computed(
  () =>
    paneDrag.value?.connectionId === props.connectionId &&
    Boolean(paneDrag.value.itemId) &&
    !paneDrag.value.tabKey &&
    paneDrag.value.from !== props.group,
);

function closeItem(itemId: string): void {
  void confirmClose(closeScope("dock", props.connectionId, itemId), () => {
    dock.close(props.connectionId, itemId);
    focusAfterMove(props.connectionId, props.group);
  });
}

function onDragOver(e: DragEvent): void {
  if (!accepts.value) return;
  e.preventDefault();
  dropping.value = true;
}

function onDrop(e: DragEvent): void {
  dropping.value = false;
  const itemId = paneDrag.value?.itemId;
  if (!accepts.value || !itemId) return;
  e.preventDefault();
  dock.move(props.connectionId, itemId, props.group);
  endPaneDrag();
  focusAfterMove(props.connectionId, props.group, itemId);
}
</script>

<template>
  <div
    class="flex shrink-0 items-center gap-1 bg-surface-50 px-2 py-1 transition-colors dark:bg-surface-900"
    :class="{
      'bg-primary-500/10! ring-2 ring-primary-500/40 ring-inset': dropping,
    }"
    :data-test="`dock-strip-${group}`"
    @dragover="onDragOver"
    @dragleave="dropping = false"
    @drop="onDrop"
  >
    <div class="flex min-w-0 flex-1 items-center gap-1 overflow-x-auto">
      <div
        v-for="item in items"
        :key="item.id"
        class="group flex shrink-0 items-center overflow-hidden rounded text-xs transition-colors"
        :class="
          item.id === activeId
            ? 'bg-surface-0 text-surface-900 shadow-sm dark:bg-surface-800 dark:text-surface-0'
            : 'text-muted-color hover:text-surface-800 dark:hover:text-surface-200'
        "
        draggable="true"
        :data-test="`dock-tab-${item.id}`"
        @dragstart="
          startPaneDrag($event, {
            connectionId,
            itemId: item.id,
            tabKey: item.tabKey,
            from: group,
          })
        "
        @dragend="endPaneDrag"
      >
        <button
          type="button"
          :aria-current="item.id === activeId ? 'true' : undefined"
          :title="item.title"
          class="flex max-w-48 min-w-0 flex-1 items-center gap-1.5 overflow-hidden px-2 py-1 text-left focus-visible:ring-2 focus-visible:ring-primary-500/35 focus-visible:outline-none focus-visible:ring-inset"
          @click="dock.activate(connectionId, item.id)"
        >
          <AppIcon v-if="item.icon" :icon="item.icon" :size="13" />
          <span class="min-w-0 flex-1 truncate">{{ item.title }}</span>
        </button>
        <TabPinButton
          :pinned="Boolean(item.pinned)"
          :title="item.title"
          @toggle="dock.togglePinned(connectionId, item.id)"
        />
        <Button
          v-if="!item.tabKey"
          type="button"
          text
          rounded
          severity="secondary"
          size="small"
          :aria-label="`Close ${item.title}`"
          :pt="{ root: 'h-4 w-4 p-0 opacity-60 hover:opacity-100' }"
          @click.stop="closeItem(item.id)"
        >
          <AppIcon :icon="{ type: 'lucide', value: 'x' }" :size="12" />
        </Button>
      </div>
    </div>
    <slot name="end" :active-id="activeId" />
  </div>
</template>
