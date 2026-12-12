<script setup lang="ts">
import { computed, ref } from "vue";
import Button from "primevue/button";
import Dialog from "primevue/dialog";
import InputText from "primevue/inputtext";
import Select from "primevue/select";
import CodeTextEditor from "../../shared/CodeTextEditor.vue";
import { dialogRoot } from "@/primevue/preset";
import type { KVNewKey } from "./types";

defineProps<{
  typeOptions: { label: string; value: string }[];
  saving: boolean;
}>();
const visible = defineModel<boolean>("visible", { required: true });
const emit = defineEmits<{ create: [key: KVNewKey] }>();

const keyName = ref("");
const type = ref("string");
const value = ref("");

const language = computed(() =>
  type.value === "json" ||
  value.value.trim().startsWith("{") ||
  value.value.trim().startsWith("[")
    ? "json"
    : "plaintext",
);

function submit(): void {
  if (!keyName.value) return;
  emit("create", { key: keyName.value, type: type.value, value: value.value });
}

// The type stays as chosen, so a run of keys of one type is quick to create.
function reset(): void {
  keyName.value = "";
  value.value = "";
}

defineExpose({ reset });
</script>

<template>
  <Dialog
    v-model:visible="visible"
    modal
    header="Create key"
    :pt="{ root: dialogRoot('max-w-2xl') }"
  >
    <div class="flex flex-col gap-4">
      <div>
        <label class="mb-1 block text-xs text-surface-400">Key</label>
        <InputText
          v-model="keyName"
          class="w-full"
          aria-label="New key"
          autofocus
        />
      </div>
      <div v-if="typeOptions.length" class="w-44">
        <label class="mb-1 block text-xs text-surface-400">Type</label>
        <Select
          v-model="type"
          :options="typeOptions"
          option-label="label"
          option-value="value"
          aria-label="Type"
        />
      </div>
      <div class="h-56">
        <label class="mb-1 block text-xs text-surface-400">Value</label>
        <CodeTextEditor
          v-model:value="value"
          class="h-full"
          :language="language"
          aria-label="New key value"
        />
      </div>
    </div>
    <template #footer>
      <Button
        type="button"
        severity="secondary"
        outlined
        label="Cancel"
        @click="visible = false"
      />
      <Button
        type="button"
        label="Create"
        :loading="saving"
        :disabled="saving || !keyName"
        @click="submit"
      />
    </template>
  </Dialog>
</template>
