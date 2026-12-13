<script setup lang="ts">
import { onMounted, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import { watchDebounced } from "@vueuse/core";
import Button from "primevue/button";
import Tabs from "primevue/tabs";
import TabList from "primevue/tablist";
import Tab from "primevue/tab";
import TabPanels from "primevue/tabpanels";
import TabPanel from "primevue/tabpanel";
import AppIcon from "../components/AppIcon.vue";
import AppBreadcrumb from "../components/AppBreadcrumb.vue";
import AppPage from "../components/AppPage.vue";
import ProtocolTable from "./protocols/ProtocolTable.vue";
import MarketTable from "./protocols/MarketTable.vue";
import PluginLoadFailures from "./protocols/PluginLoadFailures.vue";
import { storeToRefs } from "pinia";
import { useProtocolsAdmin } from "../composables/useProtocolsAdmin";
import { useConfirmAction } from "../composables/useConfirmAction";
import { useConnectionsStore } from "../stores/connections";
import { useMarketStore } from "../stores/market";
import type {
  MarketEntry,
  ProtocolAdminItem,
  ProtocolAvailability,
} from "../types/projection";

const crumbs = [
  { label: "Settings", to: { name: "settings" } },
  { label: "Protocols" },
];

type ProtocolsTab = "builtin" | "external" | "market";

const route = useRoute();
const router = useRouter();

function normalizeTab(value: unknown): ProtocolsTab {
  const tabValue = Array.isArray(value) ? value[0] : value;
  return tabValue === "external" || tabValue === "market"
    ? tabValue
    : "builtin";
}

const tab = ref<ProtocolsTab>(normalizeTab(route.query.tab));

// The workspace update indicator deep-links here with ?tab=market&q=<plugin>;
// the search lives here and in the URL, so a tab round-trip or reload keeps it.
function routeSearch(): string {
  return typeof route.query.q === "string" ? route.query.q : "";
}
const marketQuery = ref(routeSearch());
watch(
  () => route.query.q,
  () => {
    marketQuery.value = routeSearch();
  },
);
watchDebounced(
  marketQuery,
  (value) => {
    if (value === routeSearch()) return;
    const query = { ...route.query };
    if (value) query.q = value;
    else delete query.q;
    void router.replace({ query });
  },
  { debounce: 300 },
);
const conns = useConnectionsStore();
const { confirmDanger } = useConfirmAction();

const {
  pluginsDir,
  failed,
  loading,
  saving,
  builtIn,
  external,
  load,
  setAvailability,
} = useProtocolsAdmin();

async function refreshAfterMarketChange(): Promise<void> {
  await Promise.all([load(), conns.refreshPlugins()]);
}

async function setProtocolAvailability(
  item: ProtocolAdminItem,
  next: ProtocolAvailability,
): Promise<void> {
  const previous = item.availability;
  await setAvailability(item, next);
  if (next !== previous) await conns.refreshPlugins();
}

const market = useMarketStore();
const {
  enabled: marketEnabled,
  entries: marketEntries,
  loading: marketLoading,
  loadError: marketError,
  installing,
  uninstalling,
} = storeToRefs(market);

function install(entry: MarketEntry): Promise<void> {
  return market.install(entry, refreshAfterMarketChange);
}

function confirmUninstall(entry: MarketEntry): void {
  confirmDanger({
    header: "Uninstall plugin",
    message: `Uninstall ${entry.displayName}? Existing connections that use this protocol will stop working until it is installed again.`,
    acceptLabel: "Uninstall",
    accept: () => market.uninstall(entry, refreshAfterMarketChange),
  });
}

function setTab(value: string): void {
  const next = normalizeTab(value);
  tab.value = next;
  const query = { ...route.query };
  if (next === "builtin") {
    delete query.tab;
  } else {
    query.tab = next;
  }
  void router.replace({ query });
}

watch(
  () => route.query.tab,
  (value) => {
    tab.value = normalizeTab(value);
  },
);

onMounted(() => {
  void load();
  void market.load();
});
</script>

<template>
  <div class="h-full overflow-y-auto">
    <AppPage :fill="false">
      <AppBreadcrumb :items="crumbs" />

      <div class="flex flex-col gap-1">
        <h1 class="text-2xl font-semibold text-surface-900 dark:text-surface-0">
          Protocols
        </h1>
        <p class="text-sm text-muted-color">
          Control built-in protocols, installed plugins, and Marketplace
          installs from one place. Admins-only protocols are hidden from
          everyone else; disabled protocols cannot open a session.
        </p>
      </div>

      <Tabs
        :value="tab"
        lazy
        scrollable
        :pt="{
          root: 'flex min-w-0 flex-col',
          tabpanels: { root: 'overflow-visible pt-4' },
          tabpanel: { root: 'focus-visible:outline-none' },
        }"
        @update:value="setTab(String($event))"
      >
        <TabList>
          <Tab value="builtin">
            <AppIcon :icon="{ type: 'lucide', value: 'box' }" :size="14" />
            Built-in
            <span class="text-muted-color">({{ builtIn.length }})</span>
          </Tab>
          <Tab value="external">
            <AppIcon :icon="{ type: 'lucide', value: 'puzzle' }" :size="14" />
            Installed plugins
            <span class="text-muted-color">({{ external.length }})</span>
            <span
              v-if="failed.length"
              class="inline-flex text-amber-500"
              :title="`${failed.length} plugin(s) failed to load`"
            >
              <AppIcon
                :icon="{ type: 'lucide', value: 'triangle-alert' }"
                :size="14"
              />
              <span class="sr-only"
                >{{ failed.length }} plugin(s) failed to load</span
              >
            </span>
          </Tab>
          <Tab value="market">
            <AppIcon :icon="{ type: 'lucide', value: 'store' }" :size="14" />
            Marketplace
            <span class="text-muted-color">({{ marketEntries.length }})</span>
          </Tab>
        </TabList>
        <TabPanels>
          <TabPanel value="builtin">
            <div class="min-h-112">
              <ProtocolTable
                :protocols="builtIn"
                :loading="loading"
                :saving="saving"
                empty-text="No built-in protocols."
                @set-availability="setProtocolAvailability"
              />
            </div>
          </TabPanel>

          <TabPanel value="external">
            <PluginLoadFailures :failures="failed" class="mb-4" />
            <div
              v-if="!loading && !external.length"
              class="flex min-h-112 flex-col items-center justify-center gap-2 py-12 text-center"
            >
              <AppIcon
                :icon="{ type: 'lucide', value: 'puzzle' }"
                :size="28"
                class="text-surface-300"
              />
              <p class="font-medium text-surface-700 dark:text-surface-200">
                No plugin protocols installed
              </p>
              <p v-if="pluginsDir" class="max-w-sm text-sm text-muted-color">
                Install a plugin from the Marketplace, or drop a private plugin
                binary into
                <code
                  class="rounded bg-surface-100 px-1 py-0.5 text-surface-700 dark:bg-surface-800 dark:text-surface-200"
                  >{{ pluginsDir }}</code
                >
                on the server and restart the gateway.
              </p>
              <p v-else class="max-w-sm text-sm text-muted-color">
                Plugin loading is disabled on this server.
              </p>
            </div>
            <div v-else class="min-h-112">
              <ProtocolTable
                :protocols="external"
                :loading="loading"
                :saving="saving"
                show-status
                empty-text="No plugin protocols installed."
                @set-availability="setProtocolAvailability"
              />
            </div>
          </TabPanel>

          <TabPanel value="market">
            <div
              v-if="!marketLoading && marketError"
              role="alert"
              class="flex min-h-112 flex-col items-center justify-center gap-2 py-12 text-center"
            >
              <AppIcon
                :icon="{ type: 'lucide', value: 'circle-alert' }"
                :size="28"
                class="text-surface-300"
              />
              <p class="font-medium text-surface-700 dark:text-surface-200">
                Couldn't load the plugin market
              </p>
              <p class="max-w-sm text-sm text-muted-color">
                {{ marketError }}
              </p>
              <Button
                label="Retry"
                severity="secondary"
                outlined
                size="small"
                @click="market.load()"
              />
            </div>
            <div
              v-else-if="!marketLoading && !marketEnabled"
              class="flex min-h-112 flex-col items-center justify-center gap-2 py-12 text-center"
            >
              <AppIcon
                :icon="{ type: 'lucide', value: 'store' }"
                :size="28"
                class="text-surface-300"
              />
              <p class="font-medium text-surface-700 dark:text-surface-200">
                Marketplace unavailable
              </p>
              <p class="max-w-sm text-sm text-muted-color">
                The plugin registry is disabled or unreachable. Configure
                <code
                  class="rounded bg-surface-100 px-1 py-0.5 text-surface-700 dark:bg-surface-800 dark:text-surface-200"
                  >plugins.market</code
                >
                on the server to enable it.
              </p>
            </div>
            <div v-else class="min-h-112">
              <MarketTable
                :entries="marketEntries"
                :loading="marketLoading"
                :installing="installing"
                :uninstalling="uninstalling"
                v-model:query="marketQuery"
                @install="install"
                @uninstall="confirmUninstall"
              />
            </div>
          </TabPanel>
        </TabPanels>
      </Tabs>
    </AppPage>
  </div>
</template>
