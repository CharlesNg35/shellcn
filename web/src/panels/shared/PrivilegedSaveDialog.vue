<script setup lang="ts">
import type { ResourceIdentity, Row } from "@/types/projection";
import ActionConfirmDialog from "./ActionConfirmDialog.vue";
import type { PrivilegedSave } from "./usePrivilegedSave";

defineProps<{
  save: PrivilegedSave;
  connectionId: string;
  resource?: ResourceIdentity | null;
  record?: Row | null;
}>();
</script>

<template>
  <ActionConfirmDialog
    :action="save.action.value"
    :busy="false"
    :error="null"
    :connection-id="connectionId"
    :resource="resource ?? null"
    :record="record ?? null"
    :target-count="1"
    :view="save.view.value"
    @submit="save.accept"
    @cancel="save.cancel"
  />
</template>
