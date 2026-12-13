<script setup lang="ts">
import { computed, nextTick, ref, watch } from "vue";
import Button from "primevue/button";
import Dialog from "primevue/dialog";
import IconField from "primevue/iconfield";
import InputIcon from "primevue/inputicon";
import InputText from "primevue/inputtext";
import Listbox from "primevue/listbox";
import Skeleton from "primevue/skeleton";
import AppIcon from "@/components/AppIcon.vue";
import {
  searchFieldClass,
  searchIconLeftClass,
  searchInputClass,
} from "@/primevue/preset";
import AppAlert from "@/components/AppAlert.vue";
import { useSnippets, type Snippet } from "./useSnippets";
import type { TerminalSnippetsConfig } from "@/types/projection";

const props = defineProps<{
  connectionId: string;
  config: TerminalSnippetsConfig;
  target: string;
  mac: boolean;
}>();
const visible = defineModel<boolean>("visible", { required: true });
const emit = defineEmits<{
  insert: [text: string, run: boolean];
}>();

const snippets = useSnippets(
  () => props.connectionId,
  () => props.config,
);
const query = ref("");
const selected = ref<Snippet | null>(null);
const filterInput = ref<InstanceType<typeof InputText> | null>(null);

const filtered = computed(() => {
  const q = query.value.trim().toLowerCase();
  if (!q) return snippets.items.value;
  return snippets.items.value.filter(
    (s) => s.name.toLowerCase().includes(q) || s.body.toLowerCase().includes(q),
  );
});

watch(filtered, (list) => {
  if (!selected.value || !list.includes(selected.value)) {
    selected.value = list[0] ?? null;
  }
});

watch(visible, (open) => {
  if (!open) return;
  query.value = "";
  void snippets.load().then(() => {
    selected.value = filtered.value[0] ?? null;
  });
});

function focusFilter(): void {
  void nextTick(() => {
    const el = (filterInput.value as unknown as { $el?: HTMLElement })?.$el;
    el?.focus();
  });
}

function move(step: number): void {
  const list = filtered.value;
  if (!list.length) return;
  const index = selected.value ? list.indexOf(selected.value) : -1;
  selected.value = list[(index + step + list.length) % list.length];
  void nextTick(() =>
    document
      .querySelector('[data-test="snippet-palette"] [data-p-selected="true"]')
      ?.scrollIntoView({ block: "nearest" }),
  );
}

async function choose(run: boolean, snippet = selected.value): Promise<void> {
  if (!snippet || snippets.running.value) return;
  const text = await snippets.resolve(snippet);
  if (text === null) return;
  visible.value = false;
  emit("insert", text, run);
}

function onKey(event: KeyboardEvent): void {
  if (event.key === "ArrowDown") {
    event.preventDefault();
    move(1);
  } else if (event.key === "ArrowUp") {
    event.preventDefault();
    move(-1);
  } else if (event.key === "Enter") {
    event.preventDefault();
    void choose(event.ctrlKey || event.metaKey);
  }
}

const runKeys = computed(() => (props.mac ? "⌘↵" : "Ctrl+↵"));
</script>

<template>
  <Dialog
    v-model:visible="visible"
    modal
    dismissable-mask
    position="top"
    header="Snippets"
    :style="{ width: 'min(36rem, calc(100vw - 2rem))' }"
    @show="focusFilter"
  >
    <div
      class="flex flex-col gap-2"
      data-test="snippet-palette"
      @keydown="onKey"
    >
      <p class="text-xs text-surface-500 dark:text-surface-400">
        Into {{ target }}.
      </p>
      <IconField :class="searchFieldClass">
        <InputIcon :class="searchIconLeftClass">
          <AppIcon :icon="{ type: 'lucide', value: 'search' }" :size="14" />
        </InputIcon>
        <InputText
          ref="filterInput"
          v-model="query"
          :class="searchInputClass"
          placeholder="Filter snippets"
          aria-label="Filter snippets"
          :aria-controls="'snippet-palette-list'"
        />
      </IconField>

      <div v-if="snippets.loading.value" class="flex flex-col gap-1.5 py-1">
        <Skeleton v-for="i in 4" :key="i" height="2.25rem" />
      </div>
      <AppAlert
        v-else-if="snippets.error.value"
        tone="danger"
        title="Snippets could not be loaded"
      >
        <div class="flex items-center gap-2">
          <span class="min-w-0 flex-1 truncate">{{
            snippets.error.value
          }}</span>
          <Button
            type="button"
            size="small"
            label="Retry"
            severity="secondary"
            outlined
            @click="snippets.load(true)"
          />
        </div>
      </AppAlert>
      <Listbox
        v-else
        id="snippet-palette-list"
        v-model="selected"
        :options="filtered"
        option-label="name"
        data-key="id"
        scroll-height="18rem"
        aria-label="Snippets"
        :empty-message="
          snippets.items.value.length
            ? 'No snippet matches the filter.'
            : 'No snippets yet.'
        "
        @option-dblclick="choose(false, $event.value)"
      >
        <template #option="{ option }">
          <div class="flex min-w-0 flex-col gap-0.5">
            <span class="truncate font-medium">{{ option.name }}</span>
            <code
              class="truncate font-mono text-xs text-surface-500 dark:text-surface-400"
              >{{ option.body }}</code
            >
          </div>
        </template>
      </Listbox>
    </div>
    <template #footer>
      <span class="mr-auto text-xs text-surface-500 dark:text-surface-400">
        ↵ inserts · {{ runKeys }} runs
      </span>
      <Button
        type="button"
        label="Insert"
        severity="secondary"
        outlined
        size="small"
        :disabled="!selected"
        :loading="snippets.running.value"
        @click="choose(false)"
      />
      <Button
        type="button"
        label="Run"
        size="small"
        :disabled="!selected"
        :loading="snippets.running.value"
        @click="choose(true)"
      />
    </template>
  </Dialog>
</template>
