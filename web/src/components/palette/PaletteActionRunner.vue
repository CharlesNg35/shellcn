<script setup lang="ts">
import { nextTick, ref, watch } from "vue";
import ActionBar from "@/panels/shared/ActionBar.vue";
import { usePaletteActionStore } from "@/stores/paletteAction";
import { useNotify } from "@/composables/useNotify";

// Runs a palette-chosen action through the regular ActionBar so it gets the
// same confirmation, input form, dock and result handling as its header
// button. The bar itself is visually hidden; its dialogs are not.
const store = usePaletteActionStore();
const host = ref<HTMLElement | null>(null);
const notify = useNotify();

watch(
  () => store.pending?.nonce,
  async (nonce) => {
    if (!nonce) return;
    await nextTick();
    const button = host.value?.querySelector<HTMLButtonElement>(
      "button:not([disabled])",
    );
    if (button) button.click();
    else {
      notify.warn(
        `${store.pending?.action.label ?? "Action"} is not available`,
        "It cannot run on this connection right now.",
      );
    }
  },
);
</script>

<template>
  <div v-if="store.pending" ref="host" class="sr-only" inert>
    <ActionBar
      :key="store.pending.nonce"
      :connection-id="store.pending.connectionId"
      :actions="[store.pending.action]"
    />
  </div>
</template>
