<script setup lang="ts">
import { computed, ref } from "vue";
import { RouterLink, useRoute, useRouter } from "vue-router";
import { useStorage } from "@vueuse/core";
import Button from "primevue/button";
import IconField from "primevue/iconfield";
import InputIcon from "primevue/inputicon";
import InputText from "primevue/inputtext";
import { useAuthStore } from "@/stores/auth";
import { useConnectionDialogsStore } from "@/stores/connectionDialogs";
import { useSignOutConfirm } from "@/panels/core/closeGuard";
import AppIcon from "../AppIcon.vue";
import AppLogo from "../AppLogo.vue";
import ThemeToggle from "../ThemeToggle.vue";
import NotificationCenter from "../NotificationCenter.vue";
import ConnectionSidebar from "../ConnectionSidebar.vue";
import { shortcutKeys } from "@/composables/keymap";
import {
  searchFieldClass,
  searchIconLeftClass,
  searchInputClass,
} from "@/primevue/preset";

withDefaults(
  defineProps<{
    collapsed: boolean;
    error: string | null;
    canCollapse?: boolean;
    pinnable?: boolean;
    pinned?: boolean;
  }>(),
  { canCollapse: true, pinnable: false, pinned: false },
);

const emit = defineEmits<{
  "update:collapsed": [value: boolean];
  "update:pinned": [value: boolean];
  palette: [];
}>();

const auth = useAuthStore();
const dialogs = useConnectionDialogsStore();
const route = useRoute();
const router = useRouter();

const query = ref("");
const menuOpen = useStorage("shellcn:sidebar-menu:open", true);
const userLabel = computed(
  () => auth.user?.displayName || auth.user?.username || "",
);
const activeId = computed(() =>
  route.name === "connection" ? String(route.params.id) : null,
);
const paletteHint = shortcutKeys().palette;

const loggingOut = ref(false);
const confirmSignOut = useSignOutConfirm();

async function onLogout(): Promise<void> {
  if (loggingOut.value) return;
  await confirmSignOut(async () => {
    loggingOut.value = true;
    try {
      await auth.logout();
      await router.push({ name: "login" });
    } finally {
      loggingOut.value = false;
    }
  });
}

function onMenuEnter(el: Element): void {
  const node = el as HTMLElement;
  node.style.height = "0";
  node.style.opacity = "0";
  void node.offsetHeight;
  node.style.height = `${node.scrollHeight}px`;
  node.style.opacity = "1";
}
function onMenuAfterEnter(el: Element): void {
  const node = el as HTMLElement;
  node.style.height = "";
  node.style.opacity = "";
}
function onMenuLeave(el: Element): void {
  const node = el as HTMLElement;
  node.style.height = `${node.scrollHeight}px`;
  node.style.opacity = "1";
  void node.offsetHeight;
  node.style.height = "0";
  node.style.opacity = "0";
}

const navLinks = [
  { name: "credentials", label: "Credentials", icon: "key" },
  { name: "recordings", label: "Recordings", icon: "video" },
  { name: "settings", label: "Settings", icon: "settings" },
] as const;

const linkBase =
  "mx-2 flex items-center gap-2.5 rounded-md px-2 py-2 text-sm text-surface-600 transition-colors hover:bg-surface-200 hover:text-surface-900 focus-visible:ring-2 focus-visible:ring-primary-500/40 focus-visible:outline-none dark:text-surface-300 dark:hover:bg-surface-800 dark:hover:text-surface-100";
const linkActive =
  "bg-primary-50 font-medium text-primary-700 ring-1 ring-primary-200/70 dark:bg-primary-950/40 dark:text-primary-200 dark:ring-primary-900/60";

function setCollapsed(value: boolean): void {
  emit("update:collapsed", value);
}
</script>

<template>
  <div class="flex h-full min-h-0 flex-col">
    <div
      class="flex items-center gap-1 py-3.5"
      :class="collapsed ? 'flex-col px-2' : 'justify-between px-4'"
    >
      <RouterLink
        :to="{ name: 'home' }"
        title="ShellCN"
        aria-label="ShellCN"
        class="flex shrink-0 items-center gap-2 rounded font-semibold text-surface-900 focus-visible:ring-2 focus-visible:ring-primary-500/40 focus-visible:outline-none dark:text-surface-0"
      >
        <AppLogo :size="28" class="shrink-0 text-primary-600" />
        <span
          v-show="!collapsed && !pinnable"
          class="whitespace-nowrap"
          data-test="sidebar-wordmark"
          aria-hidden="true"
          >ShellCN</span
        >
      </RouterLink>
      <div class="flex items-center gap-1" :class="collapsed ? 'flex-col' : ''">
        <NotificationCenter size="small" :icon-size="16" />
        <ThemeToggle size="small" :icon-size="16" />
        <Button
          v-if="pinnable && !collapsed"
          text
          rounded
          severity="secondary"
          size="small"
          :title="
            pinned
              ? 'Fold the sidebar on small screens'
              : 'Keep the sidebar open'
          "
          :aria-label="pinned ? 'Unpin sidebar' : 'Pin sidebar open'"
          :aria-pressed="pinned"
          data-test="sidebar-pin"
          @click="emit('update:pinned', !pinned)"
        >
          <AppIcon
            :icon="{ type: 'lucide', value: pinned ? 'pin-off' : 'pin' }"
            :size="16"
          />
        </Button>
        <Button
          v-if="canCollapse"
          text
          rounded
          severity="secondary"
          size="small"
          :title="collapsed ? 'Expand sidebar' : 'Collapse sidebar'"
          :aria-label="collapsed ? 'Expand sidebar' : 'Collapse sidebar'"
          :aria-expanded="!collapsed"
          @click="setCollapsed(!collapsed)"
        >
          <AppIcon
            :icon="{
              type: 'lucide',
              value: collapsed ? 'panel-left-open' : 'panel-left-close',
            }"
            :size="16"
          />
        </Button>
      </div>
    </div>

    <div v-if="!collapsed" class="flex flex-col gap-2 px-3 pb-2">
      <Button
        severity="secondary"
        outlined
        size="small"
        class="w-full justify-start"
        aria-keyshortcuts="Control+K Meta+K"
        data-test="open-palette"
        @click="emit('palette')"
      >
        <AppIcon :icon="{ type: 'lucide', value: 'command' }" :size="14" />
        <span class="flex-1 text-left">Search everything…</span>
        <kbd
          class="font-mono text-[10px] text-muted-color pointer-coarse:hidden"
          >{{ paletteHint }}</kbd
        >
      </Button>
      <IconField :class="searchFieldClass">
        <InputIcon :class="searchIconLeftClass">
          <AppIcon :icon="{ type: 'lucide', value: 'search' }" :size="15" />
        </InputIcon>
        <InputText
          v-model="query"
          type="search"
          placeholder="Filter connections"
          aria-label="Filter connections"
          :class="searchInputClass"
        />
      </IconField>
    </div>
    <div v-else class="flex justify-center pb-2">
      <Button
        text
        rounded
        severity="secondary"
        size="small"
        :title="`Search everything (${paletteHint})`"
        aria-label="Search everything"
        @click="emit('palette')"
      >
        <AppIcon :icon="{ type: 'lucide', value: 'search' }" :size="16" />
      </Button>
    </div>

    <nav
      class="flex min-h-0 flex-1 flex-col overflow-hidden pb-4"
      :class="collapsed ? 'px-0' : 'px-2'"
      aria-label="Connections"
    >
      <p v-if="error" class="px-2 py-4 text-sm text-red-500">{{ error }}</p>
      <ConnectionSidebar
        v-else
        :active-id="activeId"
        :query="query"
        :collapsed="collapsed"
        @expand="setCollapsed(false)"
      >
        <template #create>
          <Button
            v-if="auth.canCreate"
            text
            rounded
            severity="secondary"
            size="small"
            title="Add connection"
            aria-label="Add connection"
            @click="dialogs.openCreate()"
          >
            <AppIcon :icon="{ type: 'lucide', value: 'plus' }" :size="15" />
          </Button>
        </template>
      </ConnectionSidebar>
    </nav>

    <div class="relative border-t border-surface-200 dark:border-surface-800">
      <Button
        text
        rounded
        severity="secondary"
        class="absolute top-0 right-3 z-10 h-6 w-6 -translate-y-1/2 border border-surface-200 bg-surface-50 p-0 shadow-sm dark:border-surface-700 dark:bg-surface-900"
        :title="menuOpen ? 'Hide menu' : 'Show menu'"
        :aria-label="menuOpen ? 'Hide sidebar menu' : 'Show sidebar menu'"
        :aria-expanded="menuOpen"
        aria-controls="sidebar-utility-menu"
        data-test="sidebar-menu-toggle"
        @click="menuOpen = !menuOpen"
      >
        <AppIcon
          :icon="{
            type: 'lucide',
            value: menuOpen ? 'chevron-down' : 'chevron-up',
          }"
          :size="14"
        />
      </Button>

      <Transition
        enter-active-class="overflow-hidden transition-[height,opacity] duration-200 ease-out motion-reduce:transition-none"
        leave-active-class="overflow-hidden transition-[height,opacity] duration-200 ease-in motion-reduce:transition-none"
        @enter="onMenuEnter"
        @after-enter="onMenuAfterEnter"
        @leave="onMenuLeave"
      >
        <div
          v-show="menuOpen"
          id="sidebar-utility-menu"
          :aria-hidden="!menuOpen"
          class="flex flex-col gap-1 pt-1 pb-1"
        >
          <RouterLink
            v-for="link in navLinks"
            :key="link.name"
            :to="{ name: link.name }"
            :class="[linkBase, route.name === link.name ? linkActive : '']"
            :title="collapsed ? link.label : undefined"
          >
            <AppIcon :icon="{ type: 'lucide', value: link.icon }" :size="16" />
            <span v-show="!collapsed">{{ link.label }}</span>
          </RouterLink>
        </div>
      </Transition>

      <div
        class="flex items-center gap-1 border-t border-surface-200 px-2 py-2 dark:border-surface-800"
        :class="collapsed ? 'flex-col' : ''"
      >
        <RouterLink
          :to="{ name: 'profile' }"
          class="my-1 flex min-w-0 flex-1 items-center gap-2.5 rounded-md px-2 py-1.5 hover:bg-surface-200 focus-visible:ring-2 focus-visible:ring-primary-500/40 focus-visible:outline-none dark:hover:bg-surface-800"
          :class="
            route.name === 'profile'
              ? 'bg-primary-50 dark:bg-primary-950/40'
              : ''
          "
          :title="userLabel"
        >
          <span
            class="flex h-7 w-7 shrink-0 items-center justify-center rounded-full bg-surface-200 text-surface-600 dark:bg-surface-800 dark:text-surface-300"
          >
            <AppIcon :icon="{ type: 'lucide', value: 'user' }" :size="15" />
          </span>
          <span
            v-show="!collapsed"
            class="min-w-0 flex-1 truncate text-sm text-surface-700 dark:text-surface-200"
          >
            {{ userLabel }}
          </span>
        </RouterLink>
        <Button
          text
          rounded
          severity="secondary"
          size="small"
          class="shrink-0"
          :title="loggingOut ? 'Signing out…' : 'Sign out'"
          :aria-label="loggingOut ? 'Signing out' : 'Sign out'"
          :disabled="loggingOut"
          @click="onLogout"
        >
          <AppIcon
            :icon="{
              type: 'lucide',
              value: loggingOut ? 'loader-circle' : 'log-out',
            }"
            :size="16"
            :class="loggingOut ? 'animate-spin motion-reduce:animate-none' : ''"
          />
        </Button>
      </div>
    </div>
  </div>
</template>
