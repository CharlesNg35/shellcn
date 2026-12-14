<script setup lang="ts">
import { computed } from "vue";
import PanelLoader from "@/components/PanelLoader.vue";
import type { PanelProps } from "@/panels/core/types";
import PanelError from "@/panels/shared/PanelError.vue";
import { useConfiguredStagePanel } from "@/panels/shared/usePersistentStagePanel";
import type { WasmPanelConfig } from "@/types/projection";
import {
  activateWasmPanel,
  deactivateWasmPanel,
  registerWasmPanel,
  unregisterWasmPanel,
  updateWasmPanelRect,
  wasmStageEntries,
  type WasmStageEntry,
} from "./wasmStage";

const props = defineProps<PanelProps>();

const {
  config: cfg,
  entry,
  setPlaceholder,
} = useConfiguredStagePanel<WasmPanelConfig, WasmStageEntry>(props, {
  stage: "wasm",
  panel: "wasm",
  entries: wasmStageEntries,
  register: registerWasmPanel,
  activate: activateWasmPanel,
  deactivate: deactivateWasmPanel,
  unregister: unregisterWasmPanel,
  updateRect: updateWasmPanelRect,
});
const configError = computed(() =>
  cfg.value ? null : "WASM panel config is required.",
);
</script>

<template>
  <PanelError v-if="configError" :message="configError" />
  <PanelError v-else-if="entry?.error" :message="entry.error" />
  <div
    v-else
    :ref="setPlaceholder"
    class="relative h-full min-h-0 overflow-hidden bg-surface-0 dark:bg-surface-950"
    data-test="wasm-panel-placeholder"
  >
    <PanelLoader
      v-if="entry?.loading || !entry?.srcdoc"
      class="absolute inset-0 bg-surface-0 dark:bg-surface-950"
    />
    <p class="sr-only">
      {{
        cfg?.instructions ||
        "This panel runs a sandboxed WebAssembly app declared by the active plugin."
      }}
    </p>
  </div>
</template>
