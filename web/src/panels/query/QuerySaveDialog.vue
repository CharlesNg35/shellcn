<script setup lang="ts">
import { ref, watch } from "vue";
import Button from "primevue/button";
import Dialog from "primevue/dialog";
import InputText from "primevue/inputtext";

const props = defineProps<{ query: string; suggestion: string }>();
const visible = defineModel<boolean>("visible", { required: true });
const emit = defineEmits<{ save: [name: string] }>();

const name = ref("");
const error = ref("");
const saving = ref(false);

watch(visible, (open) => {
  if (!open) return;
  name.value = props.suggestion;
  error.value = "";
  saving.value = false;
});

defineExpose({
  fail(message: string) {
    error.value = message;
    saving.value = false;
  },
});

function submit(): void {
  const trimmed = name.value.trim();
  if (!trimmed) {
    error.value = "Give the query a name.";
    return;
  }
  if (trimmed.length > 120) {
    error.value = "Use at most 120 characters.";
    return;
  }
  saving.value = true;
  emit("save", trimmed);
}
</script>

<template>
  <Dialog
    v-model:visible="visible"
    modal
    header="Save query"
    class="w-[32rem] max-w-[95vw]"
  >
    <form class="flex flex-col gap-3" @submit.prevent="submit">
      <label for="query-save-name" class="text-sm font-medium">Name</label>
      <InputText
        id="query-save-name"
        v-model="name"
        autofocus
        :invalid="Boolean(error)"
        aria-describedby="query-save-error"
        data-test="query-save-name"
      />
      <p
        v-if="error"
        id="query-save-error"
        role="alert"
        class="text-xs text-red-600 dark:text-red-400"
      >
        {{ error }}
      </p>
      <pre
        class="max-h-40 overflow-auto rounded bg-surface-50 p-2 font-mono text-[11px] whitespace-pre-wrap text-surface-600 dark:bg-surface-900 dark:text-surface-300"
        >{{ query }}</pre
      >
      <div class="flex justify-end gap-2">
        <Button
          type="button"
          severity="secondary"
          text
          label="Cancel"
          @click="visible = false"
        />
        <Button
          type="submit"
          label="Save"
          :loading="saving"
          data-test="query-save-submit"
        />
      </div>
    </form>
  </Dialog>
</template>
