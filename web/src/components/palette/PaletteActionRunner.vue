<script setup lang="ts">
import { ref, watch } from "vue";
import ActionConfirmDialog from "@/panels/shared/ActionConfirmDialog.vue";
import { useActionRunner } from "@/panels/shared/useActionRunner";
import { usePaletteActionStore } from "@/stores/paletteAction";
import type { Action } from "@/types/projection";

// Runs a palette-chosen header action of this workspace's connection through
// the shared action runner, so it gets the same confirmation, input form, dock
// and success effects as its header button.
const props = defineProps<{ connectionId: string }>();
const emit = defineEmits<{
  done: [action: Action, result?: Record<string, unknown>];
}>();

const store = usePaletteActionStore();
const used = ref(false);
const runner = useActionRunner({
  connectionId: () => props.connectionId,
  onDone: (action, result) => emit("done", action, result),
});

watch(
  () => store.pending?.nonce,
  () => {
    const req = store.take(props.connectionId);
    if (!req) return;
    used.value = true;
    runner.run(req.action, [{ resource: null, record: null }]);
  },
  { immediate: true },
);
</script>

<template>
  <ActionConfirmDialog
    v-if="used"
    :ref="runner.bindDialog"
    :action="runner.pending.value"
    :busy="runner.busy.value"
    :error="runner.error.value"
    :connection-id="connectionId"
    :resource="runner.first.value.resource"
    :record="runner.first.value.record"
    :target-count="runner.targets.value.length"
    :view="runner.view.value"
    @submit="runner.submit"
    @cancel="runner.cancel"
  />
</template>
