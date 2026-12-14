<script setup lang="ts">
import { computed, ref, watch } from "vue";
import Button from "primevue/button";
import Checkbox from "primevue/checkbox";
import Dialog from "primevue/dialog";
import InputText from "primevue/inputtext";
import type { FileEntry } from "@/types/projection";
import { formatBytes, formatDate, kindLabel, octalMode } from "./fileTypes";
import { parentPath } from "./composables/useDirectoryListing";
import FileDetailSections from "./FileDetailSections.vue";
import type { PropertiesChange } from "./composables/useFileActions";

const props = defineProps<{
  entry: FileEntry;
  canChmod: boolean;
  canChown: boolean;
  busy?: boolean;
  // Route URL answering the backend's protocol facts for this entry.
  detailsUrl?: string;
  // Reopened after its confirm was cancelled: keep what was entered.
  resume?: boolean;
}>();
const visible = defineModel<boolean>("visible", { default: false });
const emit = defineEmits<{ apply: [change: PropertiesChange] }>();

const WHO = ["Owner", "Group", "Others"] as const;
const WHAT = [
  { label: "Read", bit: 4 },
  { label: "Write", bit: 2 },
  { label: "Execute", bit: 1 },
] as const;

const initialMode = computed(() => octalMode(props.entry.mode));
// special, owner, group, others digits
const digits = ref<number[]>([0, 0, 0, 0]);
const owner = ref("");
const group = ref("");

function reset(): void {
  const mode = initialMode.value ?? "0000";
  digits.value = [...mode].map(Number);
  owner.value = props.entry.owner ?? "";
  group.value = props.entry.group ?? "";
}
watch(visible, (open) => open && !props.resume && reset(), {
  immediate: true,
});

const mode = computed(() => digits.value.join(""));

function has(who: number, bit: number): boolean {
  return ((digits.value[who + 1] ?? 0) & bit) !== 0;
}

function toggle(who: number, bit: number, on: boolean): void {
  const next = [...digits.value];
  next[who + 1] = on ? (next[who + 1] ?? 0) | bit : (next[who + 1] ?? 0) & ~bit;
  digits.value = next;
}

const change = computed<PropertiesChange>(() => {
  const out: PropertiesChange = {};
  if (props.canChmod && initialMode.value && mode.value !== initialMode.value)
    out.mode = mode.value;
  const o = owner.value.trim();
  const g = group.value.trim();
  if (props.canChown && o && o !== (props.entry.owner ?? "")) out.owner = o;
  if (props.canChown && g && g !== (props.entry.group ?? "")) out.group = g;
  return out;
});
const changed = computed(() => Object.keys(change.value).length > 0);

const facts = computed(() => {
  const e = props.entry;
  const rows: [string, string][] = [
    ["Kind", kindLabel(e)],
    ["Location", parentPath(e.path)],
  ];
  if (!e.isDir && e.size !== undefined) {
    rows.push([
      "Size",
      `${formatBytes(e.size)} (${e.size.toLocaleString()} bytes)`,
    ]);
  }
  rows.push(["Modified", formatDate(e.modTime)]);
  if (e.symlink) rows.push(["Link target", e.symlink]);
  if (e.mode) rows.push(["Mode", e.mode]);
  return rows;
});

function submit(): void {
  if (changed.value && !props.busy) emit("apply", change.value);
}
</script>

<template>
  <Dialog v-model:visible="visible" modal :header="`${entry.name} properties`">
    <form
      class="flex max-w-full flex-col gap-5"
      :class="detailsUrl ? 'w-[34rem]' : 'w-[28rem]'"
      @submit.prevent="submit"
    >
      <dl class="grid grid-cols-[8.5rem_1fr] gap-x-3 gap-y-1.5 text-sm">
        <template v-for="[label, value] in facts" :key="label">
          <dt class="text-muted-color">{{ label }}</dt>
          <dd
            class="min-w-0 break-all text-surface-900 dark:text-surface-50"
            :class="
              label === 'Mode' || label === 'Location'
                ? 'font-mono text-xs leading-5'
                : ''
            "
          >
            {{ value }}
          </dd>
        </template>
      </dl>

      <FileDetailSections
        v-if="detailsUrl && visible"
        :key="detailsUrl"
        :url="detailsUrl"
      />

      <fieldset v-if="initialMode" class="space-y-2">
        <legend
          class="flex w-full items-center justify-between text-xs font-medium text-muted-color uppercase"
        >
          Permissions
          <span
            class="font-mono text-sm text-surface-700 normal-case dark:text-surface-200"
            aria-live="polite"
          >
            {{ mode }}
          </span>
        </legend>
        <table class="w-full text-sm">
          <thead>
            <tr class="text-xs text-muted-color">
              <th scope="col" class="w-24 text-left font-normal">
                <span class="sr-only">Who</span>
              </th>
              <th
                v-for="w in WHAT"
                :key="w.label"
                scope="col"
                class="font-normal"
              >
                {{ w.label }}
              </th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(who, i) in WHO" :key="who">
              <th
                scope="row"
                class="py-1 text-left font-medium text-surface-700 dark:text-surface-200"
              >
                {{ who }}
              </th>
              <td v-for="w in WHAT" :key="w.label" class="text-center">
                <Checkbox
                  binary
                  :model-value="has(i, w.bit)"
                  :disabled="!canChmod || busy"
                  :aria-label="`${who} ${w.label.toLowerCase()}`"
                  @update:model-value="(on: boolean) => toggle(i, w.bit, on)"
                />
              </td>
            </tr>
          </tbody>
        </table>
      </fieldset>

      <fieldset v-if="entry.owner || canChown" class="grid grid-cols-2 gap-3">
        <legend class="mb-2 text-xs font-medium text-muted-color uppercase">
          Ownership
        </legend>
        <label class="space-y-1 text-sm">
          <span class="text-surface-600 dark:text-surface-300">Owner</span>
          <InputText
            v-model="owner"
            fluid
            size="small"
            placeholder="name or id"
            :disabled="!canChown || busy"
          />
        </label>
        <label class="space-y-1 text-sm">
          <span class="text-surface-600 dark:text-surface-300">Group</span>
          <InputText
            v-model="group"
            fluid
            size="small"
            placeholder="name or id"
            :disabled="!canChown || busy"
          />
        </label>
      </fieldset>

      <div class="flex justify-end gap-2">
        <Button
          type="button"
          :label="canChmod || canChown ? 'Cancel' : 'Close'"
          severity="secondary"
          outlined
          :disabled="busy"
          @click="visible = false"
        />
        <Button
          v-if="canChmod || canChown"
          type="submit"
          label="Apply"
          :loading="busy"
          :disabled="!changed || busy"
        />
      </div>
    </form>
  </Dialog>
</template>
