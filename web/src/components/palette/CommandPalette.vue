<script setup lang="ts">
import { computed, nextTick, ref, watch } from "vue";
import Dialog from "primevue/dialog";
import InputText from "primevue/inputtext";
import Listbox from "primevue/listbox";
import AppIcon from "../AppIcon.vue";
import { dialogRoot } from "@/primevue/preset";
import { PaletteGroup, searchPalette, type PaletteItem } from "./paletteSearch";
import { usePaletteItems, type PaletteHooks } from "./usePaletteItems";

const props = defineProps<{ hooks: PaletteHooks }>();
const visible = defineModel<boolean>("visible", { required: true });

const query = ref("");
const highlighted = ref<string | null>(null);
const input = ref<InstanceType<typeof InputText> | null>(null);

const { items, loadResources, loadingResources, reset } = usePaletteItems(
  visible,
  props.hooks,
);

const sections = computed(() => {
  const q = query.value.trim();
  const all = searchPalette(items.value, q, q ? 12 : 6);
  return q
    ? all.filter((s) => s.group !== PaletteGroup.Recent)
    : all.filter((s) => s.group !== PaletteGroup.Connections);
});
const flat = computed<PaletteItem[]>(() =>
  sections.value.flatMap((s) => s.items),
);
const byId = computed(() => new Map(flat.value.map((i) => [i.id, i])));

// Searching is synchronous (scoring a few thousand items is sub-millisecond),
// so Enter right after typing always runs the top hit of what was typed.
watch(
  query,
  () => {
    highlighted.value = flat.value[0]?.id ?? null;
  },
  { flush: "sync" },
);

watch(flat, (next) => {
  if (!next.some((i) => i.id === highlighted.value)) {
    highlighted.value = next[0]?.id ?? null;
  }
});

// Dismissing the palette hands focus back to what opened it; running an
// item leaves focus to whatever that item opens.
let opener: HTMLElement | null = null;

watch(visible, async (open) => {
  if (!open) return;
  const active = document.activeElement;
  opener =
    active instanceof HTMLElement && active !== document.body ? active : null;
  query.value = "";
  highlighted.value = null;
  reset();
  void loadResources();
  await nextTick();
  highlighted.value = flat.value[0]?.id ?? null;
});

function move(step: number): void {
  const ids = flat.value.map((i) => i.id);
  if (!ids.length) return;
  const at = ids.indexOf(highlighted.value ?? "");
  const next =
    at < 0
      ? step > 0
        ? 0
        : ids.length - 1
      : (at + step + ids.length) % ids.length;
  highlighted.value = ids[next]!;
  void nextTick(scrollHighlighted);
}

function scrollHighlighted(): void {
  const el = document.querySelector<HTMLElement>(
    '[data-palette-list] [aria-selected="true"]',
  );
  if (el && typeof el.scrollIntoView === "function") {
    el.scrollIntoView({ block: "nearest" });
  }
}

// Listbox numbers its options over the flattened groups, headers included.
const activeDescendant = computed(() => {
  let index = 0;
  for (const section of sections.value) {
    index += 1;
    for (const item of section.items) {
      if (item.id === highlighted.value) {
        return `command-palette-list_${index}`;
      }
      index += 1;
    }
  }
  return undefined;
});

async function run(id: string | null): Promise<void> {
  const item = id ? byId.value.get(id) : undefined;
  if (!item) return;
  opener = null;
  visible.value = false;
  await nextTick();
  await item.run();
}

function onKeydown(event: KeyboardEvent): void {
  switch (event.key) {
    case "ArrowDown":
      event.preventDefault();
      move(1);
      return;
    case "ArrowUp":
      event.preventDefault();
      move(-1);
      return;
    case "PageDown":
      event.preventDefault();
      move(5);
      return;
    case "PageUp":
      event.preventDefault();
      move(-5);
      return;
    case "Enter":
      event.preventDefault();
      void run(highlighted.value);
      return;
  }
}

function onChange(event: { value: string | null }): void {
  void run(event.value ?? highlighted.value);
}

function restoreFocus(): void {
  if (opener?.isConnected) opener.focus();
  opener = null;
}

function focusInput(): void {
  const el = (input.value as unknown as { $el?: HTMLElement } | null)?.$el;
  el?.focus();
}
</script>

<template>
  <Dialog
    v-model:visible="visible"
    modal
    :show-header="false"
    dismissable-mask
    position="top"
    :pt="{
      root: dialogRoot('mt-[10vh] max-w-xl'),
      content: 'min-h-0 overflow-hidden p-0',
    }"
    aria-label="Command palette"
    @show="focusInput"
    @after-hide="restoreFocus"
  >
    <div class="flex flex-col" data-test="command-palette">
      <div
        class="flex items-center gap-2 border-b border-surface-200 px-3 dark:border-surface-800"
      >
        <AppIcon
          :icon="{ type: 'lucide', value: 'search' }"
          :size="16"
          class="shrink-0 text-muted-color"
        />
        <InputText
          ref="input"
          v-model="query"
          role="combobox"
          aria-label="Search connections, resources, actions and commands"
          :aria-expanded="flat.length > 0"
          aria-controls="command-palette-list"
          aria-autocomplete="list"
          :aria-activedescendant="activeDescendant"
          placeholder="Search connections, resources, actions…"
          autocomplete="off"
          spellcheck="false"
          :pt="{
            root: 'h-12 w-full border-0 bg-transparent px-0 text-sm text-surface-900 outline-none placeholder:text-surface-400 dark:placeholder:text-surface-500 focus:ring-0 dark:text-surface-0',
          }"
          @keydown="onKeydown"
        />
        <kbd
          class="shrink-0 rounded border border-surface-300 px-1.5 py-0.5 font-mono text-[10px] text-muted-color dark:border-surface-700"
          >Esc</kbd
        >
      </div>

      <div data-palette-list class="max-h-[min(60vh,32rem)] overflow-auto">
        <Listbox
          id="command-palette-list"
          :model-value="highlighted"
          :options="sections"
          option-label="label"
          option-value="id"
          option-group-label="group"
          option-group-children="items"
          scroll-height="none"
          :tabindex="-1"
          aria-label="Results"
          :pt="{
            root: 'border-0 bg-transparent',
            listContainer: 'overflow-visible',
            list: 'flex flex-col gap-0.5 p-1.5 outline-none',
            optionGroup:
              'px-2 pt-2 pb-1 text-[11px] font-semibold tracking-wide text-muted-color uppercase',
            option:
              'flex cursor-pointer items-center gap-2.5 rounded-md px-2.5 py-2 text-sm text-surface-700 data-[p-focused=true]:bg-surface-100 data-[p-selected=true]:bg-primary-50 data-[p-selected=true]:text-primary-800 dark:text-surface-200 dark:data-[p-focused=true]:bg-surface-800 dark:data-[p-selected=true]:bg-primary-950/50 dark:data-[p-selected=true]:text-primary-100',
            emptyMessage: 'px-3 py-6 text-center text-sm text-muted-color',
          }"
          @change="onChange"
        >
          <template #optiongroup="{ option }">
            {{ option.group }}
          </template>
          <template #option="{ option }">
            <AppIcon
              :icon="option.icon ?? { type: 'lucide', value: 'dot' }"
              :size="15"
              class="shrink-0 text-muted-color"
            />
            <span class="min-w-0 flex-1 truncate">{{ option.label }}</span>
            <span
              v-if="option.detail"
              class="max-w-[45%] shrink truncate text-xs text-muted-color"
              >{{ option.detail }}</span
            >
            <kbd
              v-if="option.shortcut"
              class="shrink-0 rounded border border-surface-300 px-1 font-mono text-[10px] text-muted-color dark:border-surface-700"
              >{{ option.shortcut }}</kbd
            >
          </template>
          <template #empty>
            <span role="status">
              {{
                query.trim()
                  ? `Nothing matches “${query.trim()}”.`
                  : "Type to search."
              }}
            </span>
          </template>
        </Listbox>
      </div>

      <div
        class="flex items-center gap-3 border-t border-surface-200 px-3 py-2 text-[11px] text-muted-color dark:border-surface-800"
      >
        <span><kbd class="font-mono">↑↓</kbd> move</span>
        <span><kbd class="font-mono">Enter</kbd> run</span>
        <span v-if="loadingResources" role="status" class="ml-auto">
          Loading resources…
        </span>
      </div>
    </div>
  </Dialog>
</template>
