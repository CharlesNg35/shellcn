<script setup lang="ts">
import { computed, ref, watch } from "vue";
import Button from "primevue/button";
import Dialog from "primevue/dialog";
import InputText from "primevue/inputtext";
import Select from "primevue/select";
import AppAlert from "@/components/AppAlert.vue";

const props = withDefaults(
  defineProps<{
    count: number;
    // Empty when the selected items currently differ.
    initialMode?: string;
    hasFolders?: boolean;
    busy?: boolean;
    // Reopened after its confirm was cancelled: keep what was entered.
    resume?: boolean;
  }>(),
  { initialMode: "0644", hasFolders: false, busy: false },
);
const visible = defineModel<boolean>("visible", { default: false });
const emit = defineEmits<{ apply: [mode: string] }>();

const presets = [
  { label: "Owner read/write, everyone read", value: "0644" },
  { label: "Owner read/write/execute, everyone read/execute", value: "0755" },
  { label: "Owner only", value: "0600" },
  { label: "Owner full access only", value: "0700" },
  { label: "Team writable", value: "0664" },
  { label: "Team writable executable", value: "0775" },
  { label: "Read-only for everyone", value: "0444" },
];

const mode = ref(props.initialMode);
watch(visible, (open) => {
  if (open && !props.resume) mode.value = props.initialMode;
});
const valid = computed(() => /^[0-7]{3,4}$/.test(mode.value.trim()));
const invalid = computed(() => Boolean(mode.value.trim()) && !valid.value);
// Without the owner execute bit nobody (not even the owner) can open a folder.
const locksFolders = computed(() => {
  if (!props.hasFolders || !valid.value) return false;
  const owner = Number(mode.value.trim().slice(-3, -2));
  return (owner & 1) === 0;
});

function submit(): void {
  if (valid.value && !props.busy) emit("apply", mode.value.trim());
}
</script>

<template>
  <Dialog v-model:visible="visible" modal header="Change permissions">
    <form class="flex w-96 max-w-full flex-col gap-4" @submit.prevent="submit">
      <div class="space-y-1">
        <p class="text-sm font-medium text-surface-900 dark:text-surface-50">
          {{ count }} {{ count === 1 ? "item" : "items" }}
        </p>
        <p class="text-sm text-surface-600 dark:text-surface-300">
          {{
            initialMode
              ? "Choose a common permission set or enter an octal mode."
              : "The selected items have different permissions. Choose the mode to apply to all of them."
          }}
        </p>
        <slot />
      </div>
      <label class="space-y-1">
        <span
          class="text-xs font-medium text-surface-500 uppercase dark:text-surface-400"
        >
          Preset
        </span>
        <Select
          v-model="mode"
          :options="presets"
          option-label="label"
          option-value="value"
          placeholder="Choose permissions"
          aria-label="Permission preset"
          fluid
          :disabled="busy"
        />
      </label>
      <label class="space-y-1">
        <span
          class="text-xs font-medium text-surface-500 uppercase dark:text-surface-400"
        >
          Octal mode
        </span>
        <InputText
          v-model="mode"
          autofocus
          placeholder="0644"
          aria-label="Octal permission mode"
          class="font-mono"
          :invalid="invalid"
          :disabled="busy"
        />
      </label>
      <small v-if="invalid" class="text-red-600 dark:text-red-400">
        Enter a 3 or 4 digit octal mode (e.g. 0644).
      </small>
      <AppAlert v-if="locksFolders" tone="warning">
        This mode removes the owner's execute bit, so the selected folders could
        no longer be opened. Folders usually need 0755 or 0750.
      </AppAlert>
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
          label="Apply"
          :loading="busy"
          :disabled="!valid || busy"
        />
      </div>
    </form>
  </Dialog>
</template>
