<script setup lang="ts">
import { useTemplateRef } from "vue";
import Button from "primevue/button";
import { useDockStore } from "@/stores/dock";
import AppIcon from "@/components/AppIcon.vue";
import DockTabStrip from "./DockTabStrip.vue";
import { useDockPane } from "./useDockPane";

const props = defineProps<{ connectionId: string }>();
const dock = useDockStore();
const pane = useTemplateRef<HTMLElement>("pane");
useDockPane(() => props.connectionId, "side", pane);
</script>

<template>
  <section
    ref="pane"
    tabindex="-1"
    aria-label="Side pane"
    data-test="dock-side"
    class="flex h-full min-w-0 flex-col border-l border-surface-200 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-primary-500/60 dark:border-surface-800"
  >
    <DockTabStrip :connection-id="connectionId" group="side">
      <template #end="{ activeId }">
        <Button
          v-if="activeId"
          type="button"
          text
          rounded
          severity="secondary"
          size="small"
          class="shrink-0"
          aria-label="Move to the bottom dock"
          title="Move to the bottom dock"
          data-test="dock-to-bottom"
          @click="dock.move(connectionId, activeId, 'bottom')"
        >
          <AppIcon
            :icon="{ type: 'lucide', value: 'panel-bottom' }"
            :size="14"
          />
        </Button>
      </template>
    </DockTabStrip>
    <div
      data-dock-pane="side"
      :data-connection="connectionId"
      class="min-h-0 flex-1 overflow-hidden"
    />
  </section>
</template>
