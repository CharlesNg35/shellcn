<script setup lang="ts">
import { computed, ref } from "vue";
import Tabs from "primevue/tabs";
import TabList from "primevue/tablist";
import Tab from "primevue/tab";
import TabPanels from "primevue/tabpanels";
import TabPanel from "primevue/tabpanel";
import DataTable from "primevue/datatable";
import Column from "primevue/column";
import Tag from "primevue/tag";
import Message from "primevue/message";
import AppIcon from "@/components/AppIcon.vue";
import SkeletonList from "@/components/SkeletonList.vue";
import CodeTextEditor from "../../shared/CodeTextEditor.vue";
import PanelError from "../../shared/PanelError.vue";
import {
  MAX_DISPLAY_CHARS,
  displayBody,
  formatBytes,
  headerValue,
  languageForContentType,
  normalizeHeaders,
  statusSeverity,
} from "./httpRequestModel";
import type { HTTPExecution } from "./useHttpExecutor";

const props = defineProps<{
  result: HTTPExecution | null;
  loading: boolean;
  error: string | null;
  cancelled: boolean;
  maxDisplayChars?: number;
}>();

defineEmits<{ retry: [] }>();

const tab = ref("body");

const headers = computed(() =>
  normalizeHeaders(props.result?.response.headers),
);
const contentType = computed(() => headerValue(headers.value, "content-type"));
const body = computed(() =>
  displayBody(
    props.result?.response.body,
    contentType.value,
    props.maxDisplayChars ?? MAX_DISPLAY_CHARS,
  ),
);
const language = computed(() =>
  body.value.truncated
    ? "plaintext"
    : languageForContentType(contentType.value, body.value.text),
);
const status = computed(() => props.result?.response.status);
const statusLabel = computed(() => {
  const r = props.result?.response;
  if (!r || r.status == null) return "No status";
  const text = r.statusText?.trim();
  if (!text) return String(r.status);
  return text.startsWith(String(r.status)) ? text : `${r.status} ${text}`;
});
const durationMs = computed(
  () => props.result?.response.durationMs ?? props.result?.elapsedMs,
);
</script>

<template>
  <section class="flex min-h-0 min-w-0 flex-col" aria-label="Response">
    <div
      class="flex min-h-[2.75rem] flex-wrap items-center gap-3 border-b border-surface-200 px-3 py-2 dark:border-surface-800"
      aria-live="polite"
      data-test="http-response-meta"
    >
      <template v-if="result && !loading">
        <Tag :severity="statusSeverity(status)" :value="statusLabel" />
        <span
          v-if="durationMs != null"
          class="text-xs text-surface-500 dark:text-surface-400"
        >
          {{ durationMs.toFixed(0) }} ms
        </span>
        <span class="text-xs text-surface-500 dark:text-surface-400">
          {{ formatBytes(body.bytes) }}
        </span>
      </template>
      <span
        v-else-if="loading"
        class="text-xs text-surface-500 dark:text-surface-400"
      >
        Sending…
      </span>
      <span v-else class="text-xs text-surface-500 dark:text-surface-400">
        Response
      </span>
    </div>

    <SkeletonList v-if="loading" :rows="6" />
    <PanelError
      v-else-if="error"
      :message="error"
      retryable
      @retry="$emit('retry')"
    />
    <div
      v-else-if="!result"
      class="flex min-h-0 flex-1 flex-col items-center justify-center gap-3 px-6 py-10 text-center"
    >
      <span
        class="flex h-11 w-11 items-center justify-center rounded-full bg-surface-100 text-surface-400 dark:bg-surface-800 dark:text-surface-500"
      >
        <AppIcon
          :icon="{ type: 'lucide', value: cancelled ? 'circle-slash' : 'send' }"
          :size="20"
        />
      </span>
      <p class="max-w-xs text-sm text-surface-500 dark:text-surface-400">
        {{
          cancelled
            ? "Request cancelled."
            : "Send a request to see the response here."
        }}
      </p>
    </div>
    <Tabs
      v-else
      :value="tab"
      class="min-h-0 flex-1"
      @update:value="tab = String($event)"
    >
      <TabList>
        <Tab value="body">Body</Tab>
        <Tab value="headers">Headers ({{ headers.length }})</Tab>
      </TabList>
      <TabPanels class="!pt-0">
        <TabPanel value="body" class="flex h-full min-h-0 flex-col">
          <Message
            v-if="body.truncated"
            severity="warn"
            size="small"
            class="m-2"
            data-test="http-body-truncated"
          >
            Response truncated for display: showing the first
            {{ formatBytes(body.text.length) }} of
            {{ formatBytes(body.bytes) }}.
          </Message>
          <p
            v-if="!body.text"
            class="p-4 text-sm text-surface-500 dark:text-surface-400"
          >
            Empty body.
          </p>
          <CodeTextEditor
            v-else
            :value="body.text"
            class="min-h-0 flex-1"
            :language="language"
            readonly
            aria-label="Response body"
          />
        </TabPanel>
        <TabPanel value="headers">
          <DataTable
            :value="headers"
            scrollable
            scroll-height="flex"
            size="small"
          >
            <template #empty>No response headers.</template>
            <Column field="key" header="Header" style="width: 35%" />
            <Column header="Value">
              <template #body="{ data }">
                <span class="break-all">{{ data.value }}</span>
              </template>
            </Column>
          </DataTable>
        </TabPanel>
      </TabPanels>
    </Tabs>
  </section>
</template>
