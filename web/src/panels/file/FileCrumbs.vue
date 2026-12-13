<script setup lang="ts">
import { computed, nextTick, ref } from "vue";
import Button from "primevue/button";
import InputText from "primevue/inputtext";
import AppIcon from "@/components/AppIcon.vue";
import { isMac, shortcutKeys } from "@/composables/keymap";

const props = defineProps<{ path: string; rootLabel?: string }>();
const emit = defineEmits<{ navigate: [path: string] }>();
const editPathKey = shortcutKeys().location.replace(" ", isMac ? "" : "+");

const crumbs = computed(() => {
  const parts = props.path.split("/").filter(Boolean);
  const out: { label: string; path: string }[] = [
    { label: props.rootLabel || "Root", path: "/" },
  ];
  let current = "";
  for (const part of parts) {
    current += `/${part}`;
    out.push({ label: part, path: current });
  }
  return out;
});

const editing = ref(false);
const draft = ref("");
const input = ref<InstanceType<typeof InputText> | null>(null);

async function edit(): Promise<void> {
  draft.value = props.path;
  editing.value = true;
  await nextTick();
  const el = (input.value as unknown as { $el?: HTMLInputElement })?.$el;
  el?.focus();
  el?.select();
}

function cancel(): void {
  editing.value = false;
}

function submit(): void {
  const next = draft.value.trim();
  editing.value = false;
  if (!next || next === props.path) return;
  emit("navigate", next.length > 1 ? next.replace(/\/+$/, "") : next);
}

defineExpose({ edit });
</script>

<template>
  <div
    class="flex shrink-0 items-center border-b border-surface-200 px-3 py-2 text-sm dark:border-surface-800"
  >
    <div class="flex shrink-0 items-center gap-1">
      <slot name="leading" />
    </div>
    <form
      v-if="editing"
      class="flex min-w-0 flex-1 items-center gap-1"
      role="search"
      aria-label="Go to folder"
      @submit.prevent="submit"
    >
      <InputText
        ref="input"
        v-model="draft"
        size="small"
        class="min-w-0 flex-1 font-mono text-xs"
        aria-label="Folder path"
        placeholder="/path/to/folder"
        spellcheck="false"
        autocomplete="off"
        @keydown.esc.prevent.stop="cancel"
        @blur="cancel"
      />
    </form>
    <nav
      v-else
      aria-label="Breadcrumb"
      class="flex min-w-0 flex-1 items-center gap-1 overflow-x-auto"
      @dblclick.self="edit"
    >
      <template v-for="(c, i) in crumbs" :key="c.path">
        <AppIcon
          v-if="i > 0"
          :icon="{ type: 'lucide', value: 'chevron-right' }"
          :size="14"
          class="shrink-0 text-surface-300"
        />
        <span
          v-if="i === crumbs.length - 1"
          aria-current="page"
          class="truncate px-2 py-1 font-medium text-surface-700 dark:text-surface-200"
        >
          <AppIcon
            v-if="i === 0 && rootLabel"
            :icon="{ type: 'lucide', value: 'database' }"
            :size="13"
            class="mr-1 inline-block text-surface-400"
          />{{ c.label }}
        </span>
        <Button
          v-else
          text
          severity="secondary"
          size="small"
          class="shrink-0"
          @click="emit('navigate', c.path)"
        >
          <AppIcon
            v-if="i === 0 && rootLabel"
            :icon="{ type: 'lucide', value: 'database' }"
            :size="13"
            class="text-surface-400"
          />
          {{ c.label }}
        </Button>
      </template>
      <span class="min-w-4 flex-1 self-stretch" @click="edit" />
    </nav>
    <Button
      v-if="!editing"
      type="button"
      text
      severity="secondary"
      size="small"
      class="shrink-0"
      :title="`Edit path (${editPathKey})`"
      aria-label="Edit path"
      :aria-keyshortcuts="isMac ? 'Meta+L' : 'Control+L'"
      @click="edit"
    >
      <template #icon>
        <AppIcon
          :icon="{ type: 'lucide', value: 'text-cursor-input' }"
          :size="15"
        />
      </template>
    </Button>
  </div>
</template>
