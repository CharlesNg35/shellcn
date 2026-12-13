<script setup lang="ts">
import { computed, nextTick, ref } from "vue";
import { useLocalStorage } from "@vueuse/core";
import Splitter from "primevue/splitter";
import SplitterPanel from "primevue/splitterpanel";
import type { PanelProps } from "../core/types";
import FileBrowserPane, { type PanePeer } from "./FileBrowserPane.vue";
import FilePaneTarget from "./FilePaneTarget.vue";
import type { FileBrowserTarget } from "./composables/useFileBrowserTargets";

const props = defineProps<PanelProps>();

// F7 splits the browser into two panes side by side; a selection copies or
// moves to the other pane's folder. The right pane can browse another
// connection, and the server then copies across.
const dual = useLocalStorage("shellcn.files.dual", false);
const sizes = useLocalStorage<number[]>("shellcn.files.dual.split", [50, 50]);
const left = ref<InstanceType<typeof FileBrowserPane> | null>(null);
const right = ref<InstanceType<typeof FileBrowserPane> | null>(null);
const focused = ref<"left" | "right">("left");

function peerOf(pane: typeof left): PanePeer | null {
  const p = pane.value;
  if (!dual.value || !p) return null;
  return { cwd: p.cwd, refresh: p.refresh, end: p.end };
}

const target = ref<FileBrowserTarget | null>(null);
const rightProps = computed(() =>
  target.value
    ? {
        connectionId: target.value.connectionId,
        panelKey: target.value.tab.key,
        source: target.value.tab.source,
        config: target.value.tab.config,
      }
    : props,
);

const leftPeer = computed(() => peerOf(right));
const rightPeer = computed(() => peerOf(left));

function focusPane(side: "left" | "right"): void {
  (side === "left" ? left : right).value?.focusList();
}

async function toggleDual(): Promise<void> {
  dual.value = !dual.value;
  await nextTick();
  if (!dual.value) focused.value = "left";
}
</script>

<template>
  <Splitter
    class="h-full min-h-0"
    :class="dual ? '' : '[&>[data-pc-section=gutter]]:hidden'"
    :gutter-size="4"
    @resizeend="dual && (sizes = $event.sizes)"
  >
    <SplitterPanel
      :size="dual ? sizes[0] : 100"
      :min-size="25"
      class="min-w-0 border-t-2"
      :class="
        dual && focused === 'left' ? 'border-primary-400' : 'border-transparent'
      "
      :role="dual ? 'region' : undefined"
      :aria-label="dual ? 'Left pane' : undefined"
    >
      <FileBrowserPane
        ref="left"
        v-bind="props"
        :dual="dual"
        :peer="leftPeer"
        @toggle-dual="toggleDual"
        @focus="focused = 'left'"
        @switch-pane="focusPane('right')"
      />
    </SplitterPanel>
    <SplitterPanel
      :size="dual ? sizes[1] : 0"
      :min-size="25"
      class="min-w-0 flex-col border-t-2"
      :class="[
        dual ? 'flex' : 'hidden',
        dual && focused === 'right'
          ? 'border-primary-400'
          : 'border-transparent',
      ]"
      :role="dual ? 'region' : undefined"
      :aria-label="dual ? 'Right pane' : undefined"
    >
      <FilePaneTarget
        v-if="dual"
        v-model="target"
        :connection-id="props.connectionId"
      />
      <FileBrowserPane
        v-if="dual"
        :key="target?.key ?? ''"
        ref="right"
        v-bind="rightProps"
        class="min-h-0 flex-1"
        dual
        :peer="rightPeer"
        @toggle-dual="toggleDual"
        @focus="focused = 'right'"
        @switch-pane="focusPane('left')"
      />
    </SplitterPanel>
  </Splitter>
</template>
