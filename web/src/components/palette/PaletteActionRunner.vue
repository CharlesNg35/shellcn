<script setup lang="ts">
import { watch } from "vue";
import ActionConfirmDialog from "@/panels/shared/ActionConfirmDialog.vue";
import { useActionRunner } from "@/panels/shared/useActionRunner";
import { usePaletteActionStore } from "@/stores/paletteAction";

// Runs a palette-chosen header action through the shared action runner, so it
// gets the same confirmation, input form, dock and result handling as its
// header button.
const store = usePaletteActionStore();
const runner = useActionRunner({
  connectionId: () => store.pending?.connectionId ?? "",
});

watch(
  () => store.pending?.nonce,
  (nonce) => {
    const request = store.pending;
    if (!nonce || !request) return;
    runner.run(request.action, [{ resource: null, record: null }]);
  },
);
</script>

<template>
  <ActionConfirmDialog
    v-if="store.pending"
    :ref="runner.bindDialog"
    :action="runner.pending.value"
    :busy="runner.busy.value"
    :error="runner.error.value"
    :connection-id="store.pending.connectionId"
    :resource="runner.first.value.resource"
    :record="runner.first.value.record"
    :target-count="runner.targets.value.length"
    :view="runner.view.value"
    @submit="runner.submit"
    @cancel="runner.cancel"
  />
</template>
