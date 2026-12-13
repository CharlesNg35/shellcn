<script setup lang="ts">
import { computed, ref } from "vue";
import Button from "primevue/button";
import Menu from "primevue/menu";
import type { MenuItem } from "primevue/menuitem";
import AppIcon from "@/components/AppIcon.vue";

const props = defineProps<{
  canBack: boolean;
  canForward: boolean;
  canUp: boolean;
  bookmarked: boolean;
  bookmarks: string[];
  recent: string[];
}>();
const emit = defineEmits<{
  back: [];
  forward: [];
  up: [];
  bookmark: [];
  navigate: [path: string];
}>();

const placesMenu = ref<InstanceType<typeof Menu> | null>(null);
const places = computed<MenuItem[]>(() => {
  const go = (path: string): MenuItem => ({
    label: path,
    command: () => emit("navigate", path),
  });
  const out: MenuItem[] = [];
  out.push({
    label: "Bookmarks",
    items: props.bookmarks.length
      ? props.bookmarks.map(go)
      : [{ label: "No bookmarks yet", disabled: true }],
  });
  if (props.recent.length)
    out.push({ label: "Recent", items: props.recent.map(go) });
  return out;
});

const navButtons = computed(() => [
  {
    key: "back",
    icon: "arrow-left",
    label: "Back",
    keys: "Alt+←",
    aria: "Alt+ArrowLeft",
    enabled: props.canBack,
  },
  {
    key: "forward",
    icon: "arrow-right",
    label: "Forward",
    keys: "Alt+→",
    aria: "Alt+ArrowRight",
    enabled: props.canForward,
  },
  {
    key: "up",
    icon: "arrow-up",
    label: "Up to parent folder",
    keys: "Alt+↑",
    aria: "Alt+ArrowUp",
    enabled: props.canUp,
  },
]);

function press(key: string): void {
  if (key === "back") emit("back");
  else if (key === "forward") emit("forward");
  else emit("up");
}
</script>

<template>
  <div class="flex shrink-0 items-center" role="group" aria-label="Navigation">
    <Button
      v-for="b in navButtons"
      :key="b.key"
      v-tooltip.bottom="`${b.label} (${b.keys})`"
      type="button"
      text
      severity="secondary"
      size="small"
      :aria-label="b.label"
      :aria-keyshortcuts="b.aria"
      :disabled="!b.enabled"
      @click="press(b.key)"
    >
      <template #icon>
        <AppIcon :icon="{ type: 'lucide', value: b.icon }" :size="15" />
      </template>
    </Button>
    <Button
      v-tooltip.bottom="bookmarked ? 'Remove bookmark' : 'Bookmark this folder'"
      type="button"
      text
      severity="secondary"
      size="small"
      :aria-label="bookmarked ? 'Remove bookmark' : 'Bookmark this folder'"
      :aria-pressed="bookmarked"
      @click="emit('bookmark')"
    >
      <template #icon>
        <AppIcon
          :icon="{
            type: 'lucide',
            value: bookmarked ? 'bookmark-check' : 'bookmark',
          }"
          :size="15"
          :class="bookmarked ? 'text-primary-500' : ''"
        />
      </template>
    </Button>
    <Button
      v-tooltip.bottom="'Bookmarks and recent folders'"
      type="button"
      text
      severity="secondary"
      size="small"
      aria-label="Bookmarks and recent folders"
      aria-haspopup="true"
      @click="placesMenu?.toggle($event)"
    >
      <template #icon>
        <AppIcon :icon="{ type: 'lucide', value: 'history' }" :size="15" />
      </template>
    </Button>
    <Menu ref="placesMenu" :model="places" popup />
  </div>
</template>
