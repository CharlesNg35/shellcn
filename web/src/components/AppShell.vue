<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from "vue";
import { RouterLink, RouterView, useRoute, useRouter } from "vue-router";
import { useDocumentVisibility, useIntervalFn, useStorage } from "@vueuse/core";
import Button from "primevue/button";
import IconField from "primevue/iconfield";
import InputIcon from "primevue/inputicon";
import InputText from "primevue/inputtext";
import { useConnectionsStore } from "../stores/connections";
import { useAuthStore } from "../stores/auth";
import { useConnectionSessionsStore } from "../stores/connectionSessions";
import { useWorkspaceStore } from "../stores/workspace";
import { useLiveSessionLifecycle } from "../composables/useLiveSessionLifecycle";
import LiveKeepAlive from "../panels/core/LiveKeepAlive";
import { useSignOutConfirm } from "../panels/core/closeGuard";
import AppIcon from "./AppIcon.vue";
import AppLogo from "./AppLogo.vue";
import ThemeToggle from "./ThemeToggle.vue";
import ConnectionFormDialog from "./ConnectionFormDialog.vue";
import ConnectionSidebar from "./ConnectionSidebar.vue";
import {
  searchFieldClass,
  searchIconLeftClass,
  searchInputClass,
} from "../primevue/preset";

const conns = useConnectionsStore();
const auth = useAuthStore();
const connectionSessions = useConnectionSessionsStore();
const route = useRoute();
const router = useRouter();

const userLabel = computed(
  () => auth.user?.displayName || auth.user?.username || "",
);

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

const query = ref("");
const error = ref<string | null>(null);

onMounted(async () => {
  connectionSessions.start();
  if (conns.loaded) return;
  try {
    await conns.load();
  } catch (e) {
    error.value = (e as Error).message;
  }
});

onUnmounted(() => connectionSessions.stop());

// Keep the presence dots honest: re-fetch the catalog on a slow cadence so a
// session opening or closing flips its dot without a manual reload. Paused
// while the tab is hidden to avoid background churn.
const visibility = useDocumentVisibility();
const { pause, resume } = useIntervalFn(
  () => {
    if (conns.loaded) void conns.refresh().catch(() => undefined);
  },
  15000,
  { immediate: false },
);
watch(visibility, (state) => (state === "visible" ? resume() : pause()), {
  immediate: true,
});

const activeId = computed(() =>
  route.name === "connection" ? String(route.params.id) : null,
);

const ws = useWorkspaceStore();
useLiveSessionLifecycle();
// A connection's workspace stays mounted exactly while its session is live, so
// hidden terminals and streams survive navigation and a disconnect tears the
// whole workspace down.
const liveWorkspacePaths = computed(() =>
  ws.connectedOrder.map(
    (id) => router.resolve({ name: "connection", params: { id } }).path,
  ),
);

const showCreate = ref(false);
const sidebarMenuOpen = useStorage("shellcn:sidebar-menu:open", true);
const sidebarCollapsed = useStorage("shellcn:sidebar:collapsed", false);

// Accordion the utility menu over its real content height so the motion tracks
// the panel instead of animating toward a guessed max-height.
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

async function onConnectionSaved(payload: {
  id: string;
  created: boolean;
}): Promise<void> {
  showCreate.value = false;
  if (payload.created) {
    await router.push({ name: "connection", params: { id: payload.id } });
  }
}
</script>

<template>
  <div
    class="flex h-full bg-surface-0 text-surface-700 dark:bg-surface-950 dark:text-surface-200"
  >
    <aside
      class="flex shrink-0 flex-col border-r border-surface-200 bg-surface-50 transition-[width] duration-200 motion-reduce:transition-none dark:border-surface-800 dark:bg-surface-900"
      :class="sidebarCollapsed ? 'w-14' : 'w-64'"
    >
      <div
        class="flex items-center gap-1 py-3.5"
        :class="sidebarCollapsed ? 'flex-col px-2' : 'justify-between px-4'"
      >
        <RouterLink
          :to="{ name: 'home' }"
          title="ShellCN"
          class="flex min-w-0 items-center gap-2 font-semibold text-surface-900 dark:text-surface-0"
        >
          <AppLogo :size="28" class="shrink-0 text-primary-600" />
          <span v-show="!sidebarCollapsed" class="truncate">ShellCN</span>
        </RouterLink>
        <div
          class="flex items-center gap-1"
          :class="sidebarCollapsed ? 'flex-col' : ''"
        >
          <ThemeToggle size="small" :icon-size="16" />
          <Button
            text
            rounded
            severity="secondary"
            size="small"
            :title="sidebarCollapsed ? 'Expand sidebar' : 'Collapse sidebar'"
            :aria-label="
              sidebarCollapsed ? 'Expand sidebar' : 'Collapse sidebar'
            "
            :aria-expanded="!sidebarCollapsed"
            @click="sidebarCollapsed = !sidebarCollapsed"
          >
            <AppIcon
              :icon="{
                type: 'lucide',
                value: sidebarCollapsed
                  ? 'panel-left-open'
                  : 'panel-left-close',
              }"
              :size="16"
            />
          </Button>
        </div>
      </div>

      <div v-show="!sidebarCollapsed" class="px-3 pb-2">
        <IconField :class="searchFieldClass">
          <InputIcon :class="searchIconLeftClass">
            <AppIcon :icon="{ type: 'lucide', value: 'search' }" :size="15" />
          </InputIcon>
          <InputText
            v-model="query"
            type="search"
            placeholder="Search connections"
            aria-label="Search connections"
            :class="searchInputClass"
          />
        </IconField>
      </div>

      <nav
        class="flex min-h-0 flex-1 flex-col overflow-hidden pb-3"
        :class="sidebarCollapsed ? 'px-0' : 'px-2'"
      >
        <p v-if="error" class="px-2 py-4 text-sm text-red-500">{{ error }}</p>
        <ConnectionSidebar
          v-else
          :active-id="activeId"
          :query="query"
          :collapsed="sidebarCollapsed"
          @expand="sidebarCollapsed = false"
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
              @click="showCreate = true"
            >
              <AppIcon :icon="{ type: 'lucide', value: 'plus' }" :size="15" />
            </Button>
          </template>
        </ConnectionSidebar>
      </nav>

      <div class="relative border-t border-surface-200 dark:border-surface-800">
        <Button
          :pt="{
            root: {
              class:
                'absolute top-0 left-1/2 z-10 flex h-6 w-6 -translate-x-1/2 -translate-y-1/2 cursor-pointer items-center justify-center rounded-full border border-surface-200 bg-surface-50 text-muted-color shadow-sm transition hover:border-surface-300 hover:text-surface-700 dark:border-surface-700 dark:bg-surface-900 dark:hover:border-surface-600 dark:hover:text-surface-200',
            },
          }"
          :title="sidebarMenuOpen ? 'Hide menu' : 'Show menu'"
          :aria-label="
            sidebarMenuOpen ? 'Hide sidebar menu' : 'Show sidebar menu'
          "
          :aria-expanded="sidebarMenuOpen"
          aria-controls="sidebar-utility-menu"
          data-test="sidebar-menu-toggle"
          @click="sidebarMenuOpen = !sidebarMenuOpen"
        >
          <AppIcon
            :icon="{
              type: 'lucide',
              value: sidebarMenuOpen ? 'chevron-down' : 'chevron-up',
            }"
            :size="14"
          />
        </Button>

        <Transition
          enter-active-class="overflow-hidden transition-[height,opacity] duration-200 ease-out"
          leave-active-class="overflow-hidden transition-[height,opacity] duration-200 ease-in"
          @enter="onMenuEnter"
          @after-enter="onMenuAfterEnter"
          @leave="onMenuLeave"
        >
          <div
            v-show="sidebarMenuOpen"
            id="sidebar-utility-menu"
            :aria-hidden="!sidebarMenuOpen"
            class="pt-1"
          >
            <RouterLink
              :to="{ name: 'credentials' }"
              class="mx-2 flex items-center gap-2.5 rounded-md px-2 py-2 text-sm text-surface-600 transition-colors hover:bg-surface-200 hover:text-surface-900 dark:text-surface-300 dark:hover:bg-surface-800 dark:hover:text-surface-100"
              :class="
                route.name === 'credentials'
                  ? 'bg-primary-50 font-medium text-primary-700 ring-1 ring-primary-200/70 dark:bg-primary-950/40 dark:text-primary-200 dark:ring-primary-900/60'
                  : ''
              "
            >
              <AppIcon :icon="{ type: 'lucide', value: 'key' }" :size="16" />
              <span v-show="!sidebarCollapsed">Credentials</span>
            </RouterLink>
            <RouterLink
              :to="{ name: 'recordings' }"
              class="mx-2 mt-1 flex items-center gap-2.5 rounded-md px-2 py-2 text-sm text-surface-600 transition-colors hover:bg-surface-200 hover:text-surface-900 dark:text-surface-300 dark:hover:bg-surface-800 dark:hover:text-surface-100"
              :class="
                route.name === 'recordings'
                  ? 'bg-primary-50 font-medium text-primary-700 ring-1 ring-primary-200/70 dark:bg-primary-950/40 dark:text-primary-200 dark:ring-primary-900/60'
                  : ''
              "
            >
              <AppIcon :icon="{ type: 'lucide', value: 'video' }" :size="16" />
              <span v-show="!sidebarCollapsed">Recordings</span>
            </RouterLink>
            <RouterLink
              :to="{ name: 'settings' }"
              class="mx-2 my-1 flex items-center gap-2.5 rounded-md px-2 py-2 text-sm text-surface-600 transition-colors hover:bg-surface-200 hover:text-surface-900 dark:text-surface-300 dark:hover:bg-surface-800 dark:hover:text-surface-100"
              :class="
                route.name === 'settings'
                  ? 'bg-primary-50 font-medium text-primary-700 ring-1 ring-primary-200/70 dark:bg-primary-950/40 dark:text-primary-200 dark:ring-primary-900/60'
                  : ''
              "
            >
              <AppIcon
                :icon="{ type: 'lucide', value: 'settings' }"
                :size="16"
              />
              <span v-show="!sidebarCollapsed">Settings</span>
            </RouterLink>
          </div>
        </Transition>

        <div
          class="flex items-center gap-1 border-t border-surface-200 px-2 py-2 dark:border-surface-800"
          :class="sidebarCollapsed ? 'flex-col' : ''"
        >
          <RouterLink
            :to="{ name: 'profile' }"
            class="my-1 flex min-w-0 flex-1 items-center gap-2.5 rounded-md px-2 py-1.5 hover:bg-surface-200 dark:hover:bg-surface-800"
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
              v-show="!sidebarCollapsed"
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
              :class="
                loggingOut ? 'animate-spin motion-reduce:animate-none' : ''
              "
            />
          </Button>
        </div>
      </div>
    </aside>

    <main class="min-w-0 flex-1 overflow-hidden">
      <RouterView v-slot="{ Component }">
        <LiveKeepAlive
          :active-key="Component ? route.path : null"
          :keys="liveWorkspacePaths"
        >
          <component :is="Component" :key="route.path" />
        </LiveKeepAlive>
      </RouterView>
    </main>

    <ConnectionFormDialog
      v-model:visible="showCreate"
      @saved="onConnectionSaved"
    />
  </div>
</template>
