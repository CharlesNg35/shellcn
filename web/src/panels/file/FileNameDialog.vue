<script setup lang="ts">
import { computed, ref, watch } from "vue";
import Button from "primevue/button";
import Dialog from "primevue/dialog";
import InputText from "primevue/inputtext";

const props = withDefaults(
  defineProps<{
    header: string;
    submitLabel: string;
    placeholder: string;
    initial?: string;
    busy?: boolean;
    selectOnFocus?: boolean;
  }>(),
  { initial: "", busy: false, selectOnFocus: false },
);
const visible = defineModel<boolean>("visible", { default: false });
const emit = defineEmits<{ submit: [name: string] }>();

const name = ref(props.initial);
watch(visible, (open) => {
  if (open) name.value = props.initial;
});

const canSubmit = computed(() => {
  const trimmed = name.value.trim();
  return Boolean(trimmed) && trimmed !== props.initial && !props.busy;
});

function submit(): void {
  if (canSubmit.value) emit("submit", name.value.trim());
}

function onFocus(event: FocusEvent): void {
  if (props.selectOnFocus) (event.target as HTMLInputElement).select();
}
</script>

<template>
  <Dialog v-model:visible="visible" modal :header="header">
    <form class="flex flex-col gap-4" @submit.prevent="submit">
      <InputText
        v-model="name"
        autofocus
        :placeholder="placeholder"
        :aria-label="placeholder"
        @focus="onFocus"
      />
      <div class="flex justify-end gap-2">
        <Button
          type="button"
          label="Cancel"
          severity="secondary"
          outlined
          :disabled="busy"
          @click="visible = false"
        />
        <Button
          type="submit"
          :label="submitLabel"
          :loading="busy"
          :disabled="!canSubmit"
        />
      </div>
    </form>
  </Dialog>
</template>
