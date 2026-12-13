<script setup lang="ts">
import { computed, ref, useId, watch } from "vue";
import Button from "primevue/button";
import Dialog from "primevue/dialog";
import InputText from "primevue/inputtext";
import { nameProblem, stemRange } from "./fileName";

const props = withDefaults(
  defineProps<{
    header: string;
    submitLabel: string;
    placeholder: string;
    initial?: string;
    initialIsDir?: boolean;
    busy?: boolean;
    selectOnFocus?: boolean;
    // Names already used in the folder; reusing one is refused up front.
    taken?: string[];
  }>(),
  {
    initial: "",
    initialIsDir: false,
    busy: false,
    selectOnFocus: false,
    taken: () => [],
  },
);
const visible = defineModel<boolean>("visible", { default: false });
const emit = defineEmits<{ submit: [name: string] }>();
const errorId = useId();

const name = ref(props.initial);
watch(visible, (open) => {
  if (open) name.value = props.initial;
});

const problem = computed(() => nameProblem(name.value, props.taken));
const canSubmit = computed(() => {
  const trimmed = name.value.trim();
  return (
    Boolean(trimmed) &&
    trimmed !== props.initial &&
    !problem.value &&
    !props.busy
  );
});

function submit(): void {
  if (canSubmit.value) emit("submit", name.value.trim());
}

function onFocus(event: FocusEvent): void {
  if (!props.selectOnFocus) return;
  const input = event.target as HTMLInputElement;
  const [start, end] = stemRange(input.value, props.initialIsDir);
  input.setSelectionRange(start, end);
}
</script>

<template>
  <Dialog v-model:visible="visible" modal :header="header">
    <form class="flex w-96 max-w-full flex-col gap-2" @submit.prevent="submit">
      <InputText
        v-model="name"
        autofocus
        :placeholder="placeholder"
        :aria-label="placeholder"
        :invalid="Boolean(problem)"
        :aria-invalid="Boolean(problem) || undefined"
        :aria-describedby="problem ? errorId : undefined"
        @focus="onFocus"
      />
      <small
        :id="errorId"
        class="min-h-4 text-xs text-red-600 dark:text-red-400"
        aria-live="polite"
      >
        {{ problem }}
      </small>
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
