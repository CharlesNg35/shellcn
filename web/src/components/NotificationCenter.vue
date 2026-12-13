<script setup lang="ts">
import { computed, ref, useId } from "vue";
import { useIntervalFn, useNow } from "@vueuse/core";
import Badge from "primevue/badge";
import Button from "primevue/button";
import Drawer from "primevue/drawer";
import {
  useNotificationsStore,
  type NotificationEntry,
  type NotificationSeverity,
} from "../stores/notifications";
import { drawerRoot } from "../primevue/preset";
import { formatRelative } from "../utils/datetime";
import AppIcon from "./AppIcon.vue";

withDefaults(
  defineProps<{
    size?: "small" | "large";
    iconSize?: number;
  }>(),
  { size: undefined, iconSize: 16 },
);

const store = useNotificationsStore();
const open = ref(false);
const drawerId = useId();
const titleId = useId();
const now = useNow({ scheduler: (cb) => useIntervalFn(cb, 30_000) });

const unread = computed(() => store.unreadCount);
const badgeValue = computed(() => (unread.value > 99 ? "99+" : unread.value));
const buttonLabel = computed(() =>
  unread.value ? `Notifications, ${unread.value} unread` : "Notifications",
);

const tones: Record<
  NotificationSeverity,
  { icon: string; accent: string; label: string }
> = {
  success: {
    icon: "circle-check",
    accent: "text-emerald-500",
    label: "Success",
  },
  info: { icon: "info", accent: "text-sky-500", label: "Info" },
  warn: { icon: "triangle-alert", accent: "text-amber-500", label: "Warning" },
  error: { icon: "circle-alert", accent: "text-rose-500", label: "Error" },
};

function absoluteTime(item: NotificationEntry): string {
  return new Date(item.at).toLocaleString();
}

function onHide(): void {
  store.markAllRead();
}
</script>

<template>
  <Button
    text
    rounded
    severity="secondary"
    :size="size"
    class="relative"
    :title="buttonLabel"
    :aria-label="buttonLabel"
    aria-haspopup="dialog"
    :aria-expanded="open"
    :aria-controls="drawerId"
    data-test="notification-center-toggle"
    @click="open = !open"
  >
    <AppIcon :icon="{ type: 'lucide', value: 'bell' }" :size="iconSize" />
    <Badge
      v-if="unread"
      :value="badgeValue"
      severity="danger"
      aria-hidden="true"
      data-test="notification-unread-badge"
      :pt="{
        root: 'pointer-events-none absolute -top-0.5 -right-0.5 flex h-4 min-w-4 items-center justify-center rounded-full bg-rose-500 px-1 text-[10px] leading-none font-semibold text-white ring-2 ring-surface-50 dark:ring-surface-900',
      }"
    />
  </Button>

  <Drawer
    :id="drawerId"
    v-model:visible="open"
    position="right"
    :aria-labelledby="titleId"
    :pt="{ root: drawerRoot('max-w-sm') }"
    @hide="onHide"
  >
    <template #header>
      <div class="flex min-w-0 flex-1 items-center gap-2">
        <h2 :id="titleId" class="truncate text-sm font-semibold">
          Notifications
        </h2>
        <span
          v-if="unread"
          class="rounded-full bg-surface-100 px-1.5 text-xs text-surface-500 dark:bg-surface-800 dark:text-surface-400"
        >
          {{ unread }} new
        </span>
      </div>
    </template>

    <div class="flex h-full min-h-0 flex-col">
      <div
        v-if="store.items.length"
        class="flex shrink-0 items-center justify-end gap-1 border-b border-surface-200 px-3 py-1.5 dark:border-surface-800"
      >
        <Button
          text
          size="small"
          severity="secondary"
          :disabled="!unread"
          data-test="notifications-mark-read"
          @click="store.markAllRead()"
        >
          <AppIcon
            :icon="{ type: 'lucide', value: 'check-check' }"
            :size="14"
          />
          Mark all read
        </Button>
        <Button
          text
          size="small"
          severity="secondary"
          data-test="notifications-clear"
          @click="store.clear()"
        >
          <AppIcon :icon="{ type: 'lucide', value: 'trash-2' }" :size="14" />
          Clear
        </Button>
      </div>

      <ol
        v-if="store.items.length"
        class="min-h-0 flex-1 divide-y divide-surface-200 overflow-auto dark:divide-surface-800"
        aria-label="Notification history"
      >
        <li
          v-for="item in store.items"
          :key="item.id"
          class="flex gap-3 px-4 py-3"
          :class="item.read ? '' : 'bg-primary-50/50 dark:bg-primary-950/20'"
          data-test="notification-item"
        >
          <AppIcon
            :icon="{ type: 'lucide', value: tones[item.severity].icon }"
            :size="16"
            class="mt-0.5 shrink-0"
            :class="tones[item.severity].accent"
          />
          <div class="min-w-0 flex-1">
            <p
              class="text-sm font-medium wrap-break-word text-surface-800 dark:text-surface-100"
            >
              <span class="sr-only">{{ tones[item.severity].label }}: </span>
              {{ item.summary }}
            </p>
            <p
              v-if="item.detail"
              class="mt-0.5 text-xs wrap-break-word whitespace-pre-line text-surface-500 dark:text-surface-400"
            >
              {{ item.detail }}
            </p>
            <time
              :datetime="new Date(item.at).toISOString()"
              :title="absoluteTime(item)"
              class="mt-1 block text-[11px] text-surface-400"
            >
              {{ formatRelative(item.at, now.getTime()) }}
            </time>
          </div>
          <Button
            text
            rounded
            size="small"
            severity="secondary"
            class="h-7 w-7 shrink-0"
            :aria-label="`Dismiss ${item.summary}`"
            title="Dismiss"
            @click="store.remove(item.id)"
          >
            <AppIcon :icon="{ type: 'lucide', value: 'x' }" :size="14" />
          </Button>
        </li>
      </ol>

      <div
        v-else
        class="flex flex-1 flex-col items-center justify-center gap-2 px-6 py-16 text-center"
        data-test="notifications-empty"
      >
        <span
          class="flex h-10 w-10 items-center justify-center rounded-full bg-surface-100 text-surface-400 dark:bg-surface-800"
        >
          <AppIcon :icon="{ type: 'lucide', value: 'bell-off' }" :size="18" />
        </span>
        <p class="text-sm font-medium text-surface-600 dark:text-surface-300">
          No notifications
        </p>
        <p class="text-xs text-surface-400">
          Messages and background task results appear here.
        </p>
      </div>
    </div>
  </Drawer>
</template>
