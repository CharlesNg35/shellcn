<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import Button from "primevue/button";
import ContextMenu from "primevue/contextmenu";
import type { MenuItem } from "primevue/menuitem";
import { useConnectionsStore } from "../stores/connections";
import { useAuthStore } from "../stores/auth";
import { useWorkspaceStore } from "../stores/workspace";
import { useConnectionDialogsStore } from "../stores/connectionDialogs";
import { useConnectionStatusStore } from "../stores/connectionStatus";
import { useRecentConnections } from "../composables/useRecentConnections";
import { useConnectionCommands } from "../composables/useConnectionCommands";
import { shortcutKeys } from "../composables/keymap";
import { usePaletteState } from "../composables/usePaletteState";
import AppIcon from "../components/AppIcon.vue";
import AppLogo from "../components/AppLogo.vue";
import SkeletonList from "../components/SkeletonList.vue";
import HomeSection from "../components/home/HomeSection.vue";
import ConnectionCard from "../components/home/ConnectionCard.vue";
import HomeEmptyState from "../components/home/HomeEmptyState.vue";
import { attentionOf } from "../components/home/attention";
import type { ConnectionSummary } from "../types/projection";

const conns = useConnectionsStore();
const auth = useAuthStore();
const ws = useWorkspaceStore();
const live = useConnectionStatusStore();
const dialogs = useConnectionDialogsStore();
const recents = useRecentConnections();
const commands = useConnectionCommands();

const MAX_CARDS = 8;

function pick(ids: string[]): ConnectionSummary[] {
  return ids
    .map((id) => conns.byId(id))
    .filter((c): c is ConnectionSummary => Boolean(c));
}

const favourites = computed(() =>
  conns.connections.filter((c) => c.favorite).slice(0, MAX_CARDS * 2),
);
const recent = computed(() => pick(recents.ids.value).slice(0, MAX_CARDS));
const liveSessions = computed(() => pick(ws.connectedOrder));
// Each card says why it needs attention. The count survives reloads and is
// the same in every browser; the most urgent come first, then the latest.
const unhealthy = computed(() =>
  conns.connections
    .flatMap((connection) => {
      const attention = attentionOf(connection, live.get(connection.id));
      return attention ? [{ connection, attention }] : [];
    })
    .sort(
      (a, b) =>
        a.attention.severity - b.attention.severity ||
        (b.connection.healthAt ?? "").localeCompare(
          a.connection.healthAt ?? "",
        ),
    ),
);
const showAllAttention = ref(false);
const attentionShown = computed(() =>
  showAllAttention.value
    ? unhealthy.value
    : unhealthy.value.slice(0, MAX_CARDS),
);

// Health recorded by other tabs and browsers since the list was loaded.
onMounted(() => {
  if (conns.loaded) void conns.refresh().catch(() => {});
});

const greeting = computed(() => {
  const name = auth.user?.displayName || auth.user?.username || "";
  return name ? `Welcome back, ${name}` : "Welcome back";
});
const paletteHint = shortcutKeys().palette;

const stats = computed(() => [
  {
    label: "Connections",
    value: conns.connections.length,
    icon: "server",
  },
  {
    label: "Live sessions",
    value: liveSessions.value.length,
    icon: "activity",
  },
  { label: "Favourites", value: favourites.value.length, icon: "star" },
  {
    label: "Need attention",
    value: unhealthy.value.length,
    icon: "triangle-alert",
    tone: unhealthy.value.length ? "text-rose-500" : "",
  },
]);

const menu = ref<InstanceType<typeof ContextMenu> | null>(null);
const menuItems = ref<MenuItem[]>([]);
function openMenu(event: MouseEvent, c: ConnectionSummary): void {
  menuItems.value = commands.menuItems(c);
  menu.value?.show(event);
}

const { paletteOpen } = usePaletteState();
function openPalette(): void {
  paletteOpen.value = true;
}
</script>

<template>
  <div class="h-full overflow-auto" data-test="home">
    <div class="mx-auto flex max-w-6xl flex-col gap-8 p-4 sm:p-8">
      <header class="flex flex-wrap items-center gap-4">
        <AppLogo :size="40" class="shrink-0 text-primary-600" />
        <div class="min-w-0 flex-1 basis-56">
          <h1
            class="text-xl font-semibold tracking-tight text-surface-900 sm:text-2xl dark:text-surface-0"
          >
            {{ greeting }}
          </h1>
          <p class="text-sm text-muted-color">
            {{ conns.connections.length }} connection{{
              conns.connections.length === 1 ? "" : "s"
            }}
            · {{ conns.plugins.length }} protocols available
          </p>
        </div>
        <div class="flex flex-wrap gap-2">
          <Button severity="secondary" outlined @click="openPalette">
            <AppIcon :icon="{ type: 'lucide', value: 'search' }" :size="15" />
            Search
            <kbd
              class="hidden font-mono text-[10px] text-muted-color sm:inline pointer-coarse:hidden"
              >{{ paletteHint }}</kbd
            >
          </Button>
          <!-- The empty state carries its own primary call to action. -->
          <Button
            v-if="auth.canCreate && (!conns.loaded || conns.connections.length)"
            @click="dialogs.openCreate()"
          >
            <AppIcon :icon="{ type: 'lucide', value: 'plus' }" :size="15" />
            New connection
          </Button>
        </div>
      </header>

      <SkeletonList v-if="!conns.loaded" :rows="6" />

      <template v-else-if="conns.connections.length">
        <dl class="grid grid-cols-2 gap-3 lg:grid-cols-4">
          <div
            v-for="s in stats"
            :key="s.label"
            class="relative min-w-0 rounded-lg border border-surface-200 py-3 pr-4 pl-11 dark:border-surface-800"
          >
            <dt class="truncate text-xs text-muted-color">
              <AppIcon
                :icon="{ type: 'lucide', value: s.icon }"
                :size="18"
                class="absolute top-1/2 left-4 -translate-y-1/2 text-muted-color"
                :class="s.tone"
              />
              {{ s.label }}
            </dt>
            <dd
              class="text-lg font-semibold text-surface-900 tabular-nums dark:text-surface-0"
            >
              {{ s.value }}
            </dd>
          </div>
        </dl>

        <HomeSection
          v-if="unhealthy.length"
          title="Need attention"
          icon="triangle-alert"
          :count="unhealthy.length"
          data-test="home-health"
        >
          <ConnectionCard
            v-for="u in attentionShown"
            :key="u.connection.id"
            :connection="u.connection"
            :reason="u.attention.reason"
            @menu="openMenu"
          />
          <template v-if="unhealthy.length > MAX_CARDS" #footer>
            <Button
              variant="link"
              size="small"
              class="self-start"
              :aria-expanded="showAllAttention"
              data-test="home-health-toggle"
              :label="
                showAllAttention ? 'Show fewer' : `Show all ${unhealthy.length}`
              "
              @click="showAllAttention = !showAllAttention"
            />
          </template>
        </HomeSection>

        <HomeSection
          title="Live sessions"
          icon="activity"
          empty="No live sessions. Open a connection to start one."
          :count="liveSessions.length"
          data-test="home-live"
        >
          <ConnectionCard
            v-for="c in liveSessions"
            :key="c.id"
            :connection="c"
            @menu="openMenu"
          />
        </HomeSection>

        <HomeSection
          title="Favourites"
          icon="star"
          empty="Star a connection from its right-click menu or the command palette to pin it here."
          :count="favourites.length"
          data-test="home-favourites"
        >
          <ConnectionCard
            v-for="c in favourites"
            :key="c.id"
            :connection="c"
            @menu="openMenu"
          />
        </HomeSection>

        <HomeSection
          title="Recent"
          icon="history"
          empty="Connections you open show up here."
          :count="recent.length"
          data-test="home-recent"
        >
          <ConnectionCard
            v-for="c in recent"
            :key="c.id"
            :connection="c"
            @menu="openMenu"
          />
        </HomeSection>
      </template>

      <HomeEmptyState v-else />
    </div>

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
