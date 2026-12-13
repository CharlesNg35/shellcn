<script setup lang="ts">
import { computed, ref, useId } from "vue";
import Button from "primevue/button";
import Menu from "primevue/menu";
import type { MenuItem } from "primevue/menuitem";
import { useTheme, type ThemeMode } from "../composables/useTheme";
import AppIcon from "./AppIcon.vue";

withDefaults(
  defineProps<{
    size?: "small" | "large";
    iconSize?: number;
  }>(),
  { size: undefined, iconSize: 18 },
);

const { mode, set } = useTheme();
const menu = ref<InstanceType<typeof Menu> | null>(null);
const open = ref(false);
const menuId = useId();

const choices: { mode: ThemeMode; label: string; icon: string }[] = [
  { mode: "light", label: "Light", icon: "sun" },
  { mode: "dark", label: "Dark", icon: "moon" },
  { mode: "system", label: "System", icon: "monitor" },
];

const current = computed(
  () => choices.find((c) => c.mode === mode.value) ?? choices[2]!,
);
const label = computed(() => `Theme: ${current.value.label}`);

const items = computed<MenuItem[]>(() =>
  choices.map((c) => ({
    key: c.mode,
    label: c.mode === mode.value ? `${c.label}, selected` : c.label,
    text: c.label,
    icon: c.icon,
    checked: c.mode === mode.value,
    command: () => set(c.mode),
  })),
);
</script>

<template>
  <Button
    text
    rounded
    severity="secondary"
    :size="size"
    :title="label"
    :aria-label="label"
    aria-haspopup="menu"
    :aria-expanded="open"
    :aria-controls="menuId"
    data-test="theme-toggle"
    @click="menu?.toggle($event)"
  >
    <AppIcon
      :key="current.icon"
      :icon="{ type: 'lucide', value: current.icon }"
      :size="iconSize"
      class="theme-toggle-icon"
      :data-theme-icon="current.icon"
    />
  </Button>
  <Menu
    :id="menuId"
    ref="menu"
    :model="items"
    popup
    @show="open = true"
    @hide="open = false"
  >
    <template #item="{ item, props: ip }">
      <a
        v-bind="ip.action"
        :data-theme-option="item.key"
        class="flex items-center gap-2"
      >
        <AppIcon
          :icon="{ type: 'lucide', value: item.icon ?? '' }"
          :size="15"
        />
        <span class="flex-1">{{ item.text }}</span>
        <AppIcon
          v-if="item.checked"
          :icon="{ type: 'lucide', value: 'check' }"
          :size="14"
          class="text-primary-500"
        />
      </a>
    </template>
  </Menu>
</template>

<style scoped>
/* Enter-only animation: an icon swap has no leave phase that an interrupted
   toggle could strand mid-transition, so exactly one visible icon is rendered. */
@media (prefers-reduced-motion: no-preference) {
  .theme-toggle-icon {
    animation: theme-icon-in 180ms ease-out;
  }
}

@keyframes theme-icon-in {
  from {
    opacity: 0;
    transform: rotate(-90deg) scale(0.6);
  }
  to {
    opacity: 1;
    transform: none;
  }
}
</style>
