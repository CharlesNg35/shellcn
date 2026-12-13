<script setup lang="ts">
import { ref } from "vue";
import { formatTimeAgo } from "@vueuse/core";
import Button from "primevue/button";
import Drawer from "primevue/drawer";
import IconField from "primevue/iconfield";
import InputIcon from "primevue/inputicon";
import InputText from "primevue/inputtext";
import Tab from "primevue/tab";
import TabList from "primevue/tablist";
import TabPanel from "primevue/tabpanel";
import TabPanels from "primevue/tabpanels";
import Tabs from "primevue/tabs";
import Tag from "primevue/tag";
import ToggleSwitch from "primevue/toggleswitch";
import AppIcon from "@/components/AppIcon.vue";
import SkeletonList from "@/components/SkeletonList.vue";
import PanelError from "../shared/PanelError.vue";
import type { QueryHistoryItem, SavedQuery } from "@/api/queryHistory";
import {
  searchFieldClass,
  searchIconLeftClass,
  searchInputClass,
} from "@/primevue/preset";
import { elapsedLabel } from "./queryResults";

defineProps<{
  history: QueryHistoryItem[];
  saved: SavedQuery[];
  hasMore: boolean;
  loading: boolean;
  error: string | null;
  scopeLabel: (scope: string) => string;
}>();

const visible = defineModel<boolean>("visible", { required: true });
const search = defineModel<string>("search", { required: true });
const onlyHere = defineModel<boolean>("onlyHere", { required: true });

const emit = defineEmits<{
  use: [query: string];
  remove: [item: QueryHistoryItem];
  clear: [];
  "load-more": [];
  "save-history": [item: QueryHistoryItem];
  overwrite: [item: SavedQuery];
  unsave: [item: SavedQuery];
  retry: [];
}>();

const tab = ref("history");

function when(iso: string): string {
  const date = new Date(iso);
  return Number.isNaN(date.getTime()) ? "" : formatTimeAgo(date);
}

function statusSeverity(status: string): "success" | "danger" | "warn" {
  if (status === "ok") return "success";
  if (status === "cancelled") return "warn";
  return "danger";
}

function use(query: string): void {
  emit("use", query);
  visible.value = false;
}
</script>

<template>
  <Drawer
    v-model:visible="visible"
    position="right"
    header="Queries"
    aria-label="Queries"
    :pt="{ content: 'flex min-h-0 flex-1 flex-col p-0' }"
  >
    <div
      class="flex shrink-0 flex-col gap-2 border-b border-surface-200 px-4 py-3 dark:border-surface-800"
    >
      <IconField :class="searchFieldClass">
        <InputIcon :class="searchIconLeftClass">
          <AppIcon :icon="{ type: 'lucide', value: 'search' }" :size="14" />
        </InputIcon>
        <InputText
          v-model="search"
          type="search"
          size="small"
          :class="searchInputClass"
          placeholder="Search queries"
          aria-label="Search queries"
          data-test="query-history-search"
        />
      </IconField>
      <label class="flex items-center gap-2 text-xs text-surface-500">
        <ToggleSwitch v-model="onlyHere" input-id="query-history-here" />
        <span>Only this console's database</span>
      </label>
    </div>
    <Tabs v-model:value="tab" class="flex min-h-0 flex-1 flex-col">
      <TabList>
        <Tab value="history" data-test="query-history-tab">History</Tab>
        <Tab value="saved" data-test="query-saved-tab">
          Saved
          <span v-if="saved.length" class="ml-1 text-surface-400">{{
            saved.length
          }}</span>
        </Tab>
      </TabList>
      <TabPanels class="min-h-0 flex-1 overflow-auto p-0">
        <TabPanel value="history">
          <SkeletonList v-if="loading && !history.length" :rows="4" />
          <PanelError
            v-else-if="error"
            :message="error"
            retryable
            @retry="emit('retry')"
          />
          <p
            v-else-if="!history.length"
            class="px-4 py-8 text-center text-sm text-surface-400"
          >
            {{
              search
                ? "No query matches your search."
                : "Queries you run here are kept for you, newest first."
            }}
          </p>
          <ul
            v-else
            class="divide-y divide-surface-100 dark:divide-surface-800"
          >
            <li
              v-for="item in history"
              :key="item.id"
              class="group flex items-start gap-1 px-2 py-1.5"
              data-test="query-history-item"
            >
              <Button
                type="button"
                text
                severity="secondary"
                class="min-w-0 flex-1 !justify-start text-left"
                :title="`Put this query in the editor\n\n${item.query}`"
                @click="use(item.query)"
              >
                <span class="flex min-w-0 flex-1 flex-col items-start gap-1">
                  <code
                    class="line-clamp-3 w-full font-mono text-xs break-all whitespace-pre-wrap text-surface-800 dark:text-surface-100"
                    >{{ item.query }}</code
                  >
                  <span
                    class="flex flex-wrap items-center gap-x-2 gap-y-1 text-[11px] text-surface-500"
                  >
                    <Tag
                      :severity="statusSeverity(item.status)"
                      :value="item.status === 'ok' ? 'OK' : item.status"
                      class="!px-1.5 !py-0 !text-[10px] capitalize"
                    />
                    <span>{{ when(item.createdAt) }}</span>
                    <span v-if="item.elapsedMs">{{
                      elapsedLabel(item.elapsedMs)
                    }}</span>
                    <span v-if="scopeLabel(item.scope)" class="truncate">{{
                      scopeLabel(item.scope)
                    }}</span>
                  </span>
                </span>
              </Button>
              <div
                class="flex shrink-0 flex-col opacity-60 group-focus-within:opacity-100 group-hover:opacity-100"
              >
                <Button
                  type="button"
                  text
                  rounded
                  size="small"
                  severity="secondary"
                  aria-label="Save query"
                  title="Save query"
                  @click="emit('save-history', item)"
                >
                  <AppIcon
                    :icon="{ type: 'lucide', value: 'bookmark-plus' }"
                    :size="14"
                  />
                </Button>
                <Button
                  type="button"
                  text
                  rounded
                  size="small"
                  severity="secondary"
                  aria-label="Remove from history"
                  title="Remove from history"
                  @click="emit('remove', item)"
                >
                  <AppIcon
                    :icon="{ type: 'lucide', value: 'trash-2' }"
                    :size="14"
                  />
                </Button>
              </div>
            </li>
          </ul>
          <div
            v-if="history.length"
            class="flex items-center justify-between gap-2 px-4 py-3"
          >
            <Button
              v-if="hasMore"
              type="button"
              size="small"
              severity="secondary"
              outlined
              label="Load older"
              @click="emit('load-more')"
            />
            <span v-else />
            <Button
              type="button"
              size="small"
              severity="danger"
              text
              label="Clear history"
              @click="emit('clear')"
            />
          </div>
        </TabPanel>
        <TabPanel value="saved">
          <p
            v-if="!saved.length"
            class="px-4 py-8 text-center text-sm text-surface-400"
          >
            {{
              search
                ? "No saved query matches your search."
                : "Save a query from the editor toolbar to keep it here."
            }}
          </p>
          <ul
            v-else
            class="divide-y divide-surface-100 dark:divide-surface-800"
          >
            <li
              v-for="item in saved"
              :key="item.id"
              class="group flex items-start gap-1 px-2 py-1.5"
              data-test="query-saved-item"
            >
              <Button
                type="button"
                text
                severity="secondary"
                class="min-w-0 flex-1 !justify-start text-left"
                :title="`Put this query in the editor\n\n${item.query}`"
                @click="use(item.query)"
              >
                <span class="flex min-w-0 flex-1 flex-col items-start gap-1">
                  <span
                    class="w-full truncate text-sm font-medium text-surface-800 dark:text-surface-100"
                    >{{ item.name }}</span
                  >
                  <code
                    class="line-clamp-2 w-full font-mono text-xs break-all whitespace-pre-wrap text-surface-500"
                    >{{ item.query }}</code
                  >
                </span>
              </Button>
              <div
                class="flex shrink-0 flex-col opacity-60 group-focus-within:opacity-100 group-hover:opacity-100"
              >
                <Button
                  type="button"
                  text
                  rounded
                  size="small"
                  severity="secondary"
                  aria-label="Replace with the editor's query"
                  title="Replace with the editor's query"
                  @click="emit('overwrite', item)"
                >
                  <AppIcon
                    :icon="{ type: 'lucide', value: 'save' }"
                    :size="14"
                  />
                </Button>
                <Button
                  type="button"
                  text
                  rounded
                  size="small"
                  severity="secondary"
                  aria-label="Delete saved query"
                  title="Delete saved query"
                  @click="emit('unsave', item)"
                >
                  <AppIcon
                    :icon="{ type: 'lucide', value: 'trash-2' }"
                    :size="14"
                  />
                </Button>
              </div>
            </li>
          </ul>
        </TabPanel>
      </TabPanels>
    </Tabs>
  </Drawer>
</template>
