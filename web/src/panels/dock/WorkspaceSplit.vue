<script setup lang="ts">
import { computed, ref, useId } from "vue";
import Splitter from "primevue/splitter";
import SplitterPanel from "primevue/splitterpanel";
import { useDockStore } from "@/stores/dock";
import DockSidePane from "./DockSidePane.vue";
import { endPaneDrag, paneDrag } from "./paneDrag";
import { useDockLayout } from "./useDockLayout";

const props = defineProps<{ connectionId: string }>();
const emit = defineEmits<{ dropTab: [key: string] }>();
const dock = useDockStore();
const layout = useDockLayout(() => props.connectionId);
const split = computed(() => layout.items("side").length > 0);
const sideSize = computed(() => dock.state(props.connectionId).sideSize);
const sidePaneId = `${useId()}-side`;
const over = ref(false);

const dragging = computed(
  () =>
    layout.canSplit.value &&
    paneDrag.value?.connectionId === props.connectionId &&
    paneDrag.value.from !== "side",
);

function onDragOver(e: DragEvent): void {
  if (!dragging.value) return;
  e.preventDefault();
  over.value = true;
}

function onDrop(e: DragEvent): void {
  over.value = false;
  const drag = paneDrag.value;
  if (!dragging.value || !drag) return;
  e.preventDefault();
  if (drag.itemId) dock.move(props.connectionId, drag.itemId, "side");
  else if (drag.tabKey) emit("dropTab", drag.tabKey);
  endPaneDrag();
}

const STEP = 2;
const BIG_STEP = 10;

// Keyboard resizing of the gutter, handled before PrimeVue's own, which only
// moves while a key is held and so ignores single presses. The store owns the
// size; the splitter follows it and updates aria-valuenow.
function onGutterKey(e: KeyboardEvent): void {
  const target = e.target as HTMLElement | null;
  if (
    !split.value ||
    target?.getAttribute("data-pc-section") !== "gutterhandle"
  )
    return;
  const step = e.shiftKey ? BIG_STEP : STEP;
  const side = sideSize.value;
  const next = {
    ArrowLeft: side + step,
    ArrowRight: side - step,
    Home: Number.POSITIVE_INFINITY,
    End: Number.NEGATIVE_INFINITY,
  }[e.key];
  if (next === undefined) return;
  e.preventDefault();
  e.stopPropagation();
  if (e.type === "keydown") dock.setSideSize(props.connectionId, next);
}
</script>

<!-- The splitter is always rendered, with the side panel at zero while it is
     empty, so the main content never changes parent and never remounts. -->
<template>
  <Splitter
    class="h-full min-h-0"
    :class="split ? '' : '[&>[data-pc-section=gutter]]:hidden'"
    :gutter-size="4"
    :pt="{
      gutterHandle: {
        'aria-label': 'Resize side pane',
        'aria-orientation': 'vertical',
        'aria-valuemin': 20,
        'aria-valuemax': 80,
        'aria-valuetext': `Side pane ${sideSize}%`,
        'aria-controls': sidePaneId,
        'data-test': 'split-gutter',
      },
    }"
    :pt-options="{ mergeProps: true }"
    @keydown.capture="onGutterKey"
    @keyup.capture="onGutterKey"
    @resizeend="split && dock.setSideSize(connectionId, $event.sizes[1] ?? 50)"
  >
    <SplitterPanel
      :size="split ? 100 - sideSize : 100"
      :min-size="20"
      class="relative min-w-0"
    >
      <slot />
      <div
        v-if="dragging"
        class="absolute inset-y-0 right-0 z-20 flex w-1/2 items-center justify-center border-2 border-dashed text-sm font-medium transition-colors"
        :class="
          over
            ? 'border-primary-500 bg-primary-500/15 text-primary-700 dark:text-primary-300'
            : 'border-surface-300 bg-surface-0/60 text-muted-color dark:border-surface-700 dark:bg-surface-950/60'
        "
        data-test="split-drop-zone"
        @dragover="onDragOver"
        @dragleave="over = false"
        @drop="onDrop"
      >
        Drop to open to the side
      </div>
    </SplitterPanel>
    <SplitterPanel
      :size="split ? sideSize : 0"
      :min-size="20"
      class="min-w-0"
      :class="split ? '' : 'hidden'"
    >
      <DockSidePane
        v-if="split"
        :id="sidePaneId"
        :connection-id="connectionId"
      />
    </SplitterPanel>
  </Splitter>
</template>
