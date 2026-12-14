<script setup lang="ts">
import { computed, nextTick, ref, watch } from "vue";
import { useResizeObserver } from "@vueuse/core";
import { VueDraggable } from "vue-draggable-plus";
import Button from "primevue/button";
import ContextMenu from "primevue/contextmenu";
import Menu from "primevue/menu";
import type { MenuItem } from "primevue/menuitem";
import AppIcon from "@/components/AppIcon.vue";
import TabPinButton from "../core/TabPinButton.vue";
import { closeScope, useCloseGuardsStore } from "@/stores/closeGuards";
import { useEndedWatchesStore } from "@/stores/endedWatches";
import type { OpenView } from "@/stores/workspace";

const props = defineProps<{
  connectionId: string;
  views: OpenView[];
  activeId?: string;
  isLive?: (view: OpenView) => boolean;
  // Id of the region that shows the active view.
  controls?: string;
}>();

const emit = defineEmits<{
  activate: [id: string];
  pin: [id: string];
  "toggle-pinned": [id: string];
  close: [id: string];
  "close-many": [ids: string[]];
  reorder: [views: OpenView[]];
}>();

const guards = useCloseGuardsStore();
const endedWatches = useEndedWatchesStore();
const strip = ref<HTMLElement | null>(null);
const overflowing = ref(false);

const tabs = computed<OpenView[]>({
  get: () => props.views,
  set: (next) => emit("reorder", next),
});

function title(v: OpenView): string {
  return subtitle(v) ? `${v.title} - ${v.subtitle}` : v.title;
}

function dirty(v: OpenView): boolean {
  return guards.isGuarded(closeScope("view", props.connectionId, v.id));
}

function liveStopped(v: OpenView): boolean {
  return endedWatches.isEnded(closeScope("view", props.connectionId, v.id));
}

function measure(): void {
  const el = strip.value;
  overflowing.value = Boolean(el && el.scrollWidth > el.clientWidth + 1);
}

useResizeObserver(strip, measure);
watch(
  () => props.views.length,
  () => void nextTick(measure),
);

watch(
  () => [props.activeId, props.views.length] as const,
  async ([id]) => {
    if (!id) return;
    await nextTick();
    const el = strip.value?.querySelector<HTMLElement>(
      "[data-active-tab='true']",
    );
    if (el && typeof el.scrollIntoView === "function") {
      el.scrollIntoView({ block: "nearest", inline: "nearest" });
    }
  },
);

const menu = ref<InstanceType<typeof ContextMenu> | null>(null);
const menuItems = ref<MenuItem[]>([]);

function closable(ids: string[]): string[] {
  return ids.filter((id) => !props.views.find((v) => v.id === id)?.pinned);
}

function openMenu(event: MouseEvent, v: OpenView): void {
  const index = props.views.findIndex((x) => x.id === v.id);
  const others = closable(
    props.views.filter((x) => x.id !== v.id).map((x) => x.id),
  );
  const right = closable(props.views.slice(index + 1).map((x) => x.id));
  const all = closable(props.views.map((x) => x.id));
  menuItems.value = [
    { label: "Close", icon: "x", command: () => emit("close", v.id) },
    {
      label: "Close others",
      icon: "copy-x",
      disabled: !others.length,
      command: () => emit("close-many", others),
    },
    {
      label: "Close to the right",
      icon: "arrow-right-to-line",
      disabled: !right.length,
      command: () => emit("close-many", right),
    },
    {
      label: "Close all",
      icon: "x-circle",
      disabled: !all.length,
      command: () => emit("close-many", all),
    },
    { separator: true },
    {
      label: v.pinned ? "Unpin" : "Pin",
      icon: v.pinned ? "pin-off" : "pin",
      command: () => emit("toggle-pinned", v.id),
    },
  ];
  menu.value?.show(event);
}

const overflowMenu = ref<InstanceType<typeof Menu> | null>(null);
const overflowItems = computed<MenuItem[]>(() =>
  props.views.map((v) => ({
    label: title(v),
    icon: v.id === props.activeId ? "check" : undefined,
    command: () => emit("activate", v.id),
  })),
);

function onAuxClick(event: MouseEvent, v: OpenView): void {
  if (event.button !== 1) return;
  event.preventDefault();
  emit("close", v.id);
}

function subtitle(v: OpenView): string | undefined {
  return v.subtitle && v.subtitle !== v.title ? v.subtitle : undefined;
}
</script>

<template>
  <div
    class="flex shrink-0 items-stretch border-b border-surface-200 bg-surface-50 dark:border-surface-800 dark:bg-surface-900"
  >
    <div
      ref="strip"
      class="no-scrollbar min-w-0 flex-1 overflow-x-auto"
      data-test="workbench-tabs"
    >
      <VueDraggable
        v-model="tabs"
        :animation="150"
        ghost-class="opacity-40"
        role="group"
        aria-label="Open views"
        class="flex w-max min-w-full items-center gap-1 px-2 py-1"
      >
        <div
          v-for="v in tabs"
          :key="v.id"
          class="group flex shrink-0 cursor-pointer items-center overflow-hidden rounded text-xs transition-colors active:cursor-pointer"
          :class="
            v.id === activeId
              ? 'bg-surface-0 text-surface-900 shadow-sm dark:bg-surface-800 dark:text-surface-0'
              : 'text-muted-color hover:text-surface-800 dark:hover:text-surface-200'
          "
          @contextmenu.prevent="openMenu($event, v)"
          @mousedown.middle.prevent
          @auxclick="onAuxClick($event, v)"
        >
          <button
            type="button"
            :title="title(v)"
            :aria-current="v.id === activeId ? 'page' : undefined"
            :aria-controls="v.id === activeId ? controls : undefined"
            data-test="view-tab"
            :data-active-tab="v.id === activeId ? 'true' : undefined"
            :data-preview-tab="v.preview ? 'true' : undefined"
            class="flex max-w-60 min-w-0 flex-1 items-center gap-1.5 overflow-hidden px-2 py-1 text-left focus-visible:ring-2 focus-visible:ring-primary-500/35 focus-visible:outline-none focus-visible:ring-inset"
            @click="emit('activate', v.id)"
            @dblclick="emit('pin', v.id)"
          >
            <AppIcon v-if="v.icon" :icon="v.icon" :size="13" />
            <span class="flex min-w-0 flex-1 items-baseline gap-1">
              <span class="truncate font-medium" :class="{ italic: v.preview }">
                {{ v.title }}
              </span>
              <span
                v-if="subtitle(v)"
                class="truncate text-[10px] text-muted-color"
              >
                {{ v.subtitle }}
              </span>
            </span>
            <span
              v-if="dirty(v)"
              class="h-1.5 w-1.5 shrink-0 rounded-full bg-amber-500"
              title="Unsaved changes"
              data-test="tab-dirty"
            />
            <span
              v-else-if="isLive?.(v) && liveStopped(v)"
              class="h-1.5 w-1.5 shrink-0 rounded-full bg-surface-400"
              title="Live updates stopped"
              data-test="tab-live-stopped"
            />
            <span
              v-else-if="isLive?.(v)"
              class="h-1.5 w-1.5 shrink-0 rounded-full bg-emerald-500"
              title="Live updates"
              data-test="tab-live"
            />
            <span v-if="dirty(v)" class="sr-only">(unsaved changes)</span>
            <span v-else-if="isLive?.(v) && liveStopped(v)" class="sr-only"
              >(live updates stopped)</span
            >
          </button>
          <TabPinButton
            :pinned="Boolean(v.pinned)"
            :title="v.title"
            @toggle="emit('toggle-pinned', v.id)"
          />
          <Button
            type="button"
            text
            rounded
            severity="secondary"
            size="small"
            :aria-label="`Close ${v.title}`"
            :title="`Close (Alt+W)`"
            :pt="{ root: 'h-4 w-4 p-0 opacity-60 hover:opacity-100' }"
            @click.stop="emit('close', v.id)"
            @dblclick.stop
          >
            <AppIcon :icon="{ type: 'lucide', value: 'x' }" :size="12" />
          </Button>
        </div>
      </VueDraggable>
    </div>
    <Button
      v-if="overflowing"
      text
      severity="secondary"
      size="small"
      class="shrink-0 rounded-none border-l border-surface-200 dark:border-surface-800"
      :aria-label="`All open views (${views.length})`"
      title="All open views"
      aria-haspopup="true"
      data-test="tab-overflow"
      @click="overflowMenu?.toggle($event)"
    >
      <AppIcon :icon="{ type: 'lucide', value: 'chevrons-down' }" :size="14" />
      <span class="text-xs">{{ views.length }}</span>
    </Button>
    <Menu
      ref="overflowMenu"
      :model="overflowItems"
      popup
      :pt="{ root: { class: 'max-h-96 overflow-auto' } }"
    >
      <template #itemicon="{ item }">
        <AppIcon
          :icon="{ type: 'lucide', value: String(item.icon ?? 'dot') }"
          :size="14"
          :class="item.icon ? '' : 'opacity-0'"
        />
      </template>
    </Menu>
    <ContextMenu ref="menu" :model="menuItems">
      <template #itemicon="{ item }">
        <AppIcon
          v-if="typeof item.icon === 'string'"
          :icon="{ type: 'lucide', value: item.icon }"
          :size="14"
        />
      </template>
    </ContextMenu>
  </div>
</template>
