<script setup lang="ts">
import { computed, ref } from "vue";
import { useClipboard } from "@vueuse/core";
import Button from "primevue/button";
import InputText from "primevue/inputtext";
import Select from "primevue/select";
import Tabs from "primevue/tabs";
import TabList from "primevue/tablist";
import Tab from "primevue/tab";
import TabPanels from "primevue/tabpanels";
import TabPanel from "primevue/tabpanel";
import { runAction } from "@/api/dataSource";
import type { HTTPClientConfig } from "@/types/projection";
import AppIcon from "@/components/AppIcon.vue";
import { useNotify } from "@/composables/useNotify";
import { inputClass } from "@/primevue/preset";
import type { PanelProps } from "../core/types";
import CodeTextEditor from "../shared/CodeTextEditor.vue";
import HTTPKeyValueEditor from "./http/HTTPKeyValueEditor.vue";
import HTTPResponseView from "./http/HTTPResponseView.vue";
import {
  activeHeaders,
  headerValue,
  languageForContentType,
  methodAllowsBody,
  toCurl,
  type HTTPResponse,
} from "./http/httpRequestModel";
import { useHttpExecutor } from "./http/useHttpExecutor";
import { useHttpRequestDraft } from "./http/useHttpRequestDraft";

const props = defineProps<PanelProps>();
const notify = useNotify();
const { copy, isSupported: canCopy } = useClipboard({ legacy: true });

const config = computed(() => props.config as HTTPClientConfig | undefined);
const request = useHttpRequestDraft(() => config.value);
const { method, url, params, headers, body } = request;
const executor = useHttpExecutor();
const { result, loading, error, cancelled } = executor;
const requestTab = ref("params");
const validation = ref<string | null>(null);

const methodOptions = computed(() =>
  request.methods.value.map((m) => ({ label: m, value: m })),
);
const routeId = computed(
  () => config.value?.executeRouteId ?? props.source?.routeId,
);
const hasBody = computed(() => methodAllowsBody(method.value));
const enabledParams = computed(
  () => params.value.filter((p) => p.enabled && p.key).length,
);
const enabledHeaders = computed(() => activeHeaders(headers.value).length);
const requestLanguage = computed(() =>
  languageForContentType(
    headerValue(activeHeaders(headers.value), "content-type"),
    body.value,
  ),
);
const responseError = computed(() => validation.value ?? error.value);

async function send(): Promise<void> {
  validation.value = null;
  if (!routeId.value) {
    validation.value = "No execute route configured.";
    return;
  }
  if (!url.value.trim()) {
    validation.value = "Enter a request URL.";
    return;
  }
  const target = routeId.value;
  const payload = {
    method: method.value,
    url: url.value.trim(),
    headers: activeHeaders(headers.value),
    body: hasBody.value ? body.value : "",
  };
  const outcome = await executor.send(
    (signal) =>
      runAction(
        props.connectionId,
        target,
        { resource: props.resource, record: props.record },
        payload,
        props.source?.params ?? {},
        "POST",
        signal,
      ) as Promise<HTTPResponse>,
  );
  if (outcome === "error") {
    notify.error("Request failed", error.value ?? undefined);
  }
}

async function copyCurl(): Promise<void> {
  try {
    await copy(toCurl(request.draft.value));
    notify.success("Copied as cURL");
  } catch (e) {
    notify.error("Copy failed", (e as Error).message);
  }
}

function onKeydown(event: KeyboardEvent): void {
  if (event.key === "Enter" && (event.ctrlKey || event.metaKey)) {
    event.preventDefault();
    if (!loading.value) void send();
  }
}
</script>

<template>
  <div class="@container flex h-full min-h-0 flex-col" @keydown="onKeydown">
    <div
      class="grid grid-cols-1 items-end gap-2 border-b border-surface-200 p-3 @md:grid-cols-[7.5rem_minmax(0,1fr)_auto] dark:border-surface-800"
    >
      <label class="flex min-w-0 flex-col gap-1">
        <span
          class="text-xs font-medium text-surface-500 dark:text-surface-400"
        >
          Method
        </span>
        <Select
          v-model="method"
          :options="methodOptions"
          option-label="label"
          option-value="value"
          class="w-full"
          aria-label="Request method"
        />
      </label>
      <label class="flex min-w-0 flex-col gap-1">
        <span
          class="text-xs font-medium text-surface-500 dark:text-surface-400"
        >
          Request URL
        </span>
        <InputText
          :model-value="url"
          placeholder="/api/health or https://example.com"
          aria-label="Request URL"
          aria-keyshortcuts="Control+Enter Meta+Enter"
          :class="inputClass"
          @update:model-value="request.setUrl($event ?? '')"
          @keyup.enter="!loading && send()"
        />
      </label>
      <div class="flex items-center gap-2 self-end">
        <Button
          v-if="loading"
          type="button"
          severity="secondary"
          @click="executor.cancel()"
        >
          <AppIcon :icon="{ type: 'lucide', value: 'square' }" :size="14" />
          Cancel
        </Button>
        <Button v-else type="button" title="Send (Ctrl+Enter)" @click="send">
          <AppIcon :icon="{ type: 'lucide', value: 'send' }" :size="14" />
          Send
        </Button>
        <Button
          v-if="canCopy"
          type="button"
          severity="secondary"
          variant="text"
          aria-label="Copy as cURL"
          title="Copy as cURL"
          :disabled="!url.trim()"
          @click="copyCurl"
        >
          <AppIcon :icon="{ type: 'lucide', value: 'terminal' }" :size="14" />
        </Button>
      </div>
    </div>

    <div class="grid min-h-0 flex-1 grid-cols-1 @3xl:grid-cols-2">
      <section
        class="flex min-h-0 min-w-0 flex-col border-b border-surface-200 @3xl:border-r @3xl:border-b-0 dark:border-surface-800"
        aria-label="Request"
      >
        <Tabs
          :value="requestTab"
          class="min-h-0 flex-1"
          @update:value="requestTab = String($event)"
        >
          <TabList>
            <Tab value="params">
              Params<span v-if="enabledParams"> ({{ enabledParams }})</span>
            </Tab>
            <Tab value="headers">
              Headers<span v-if="enabledHeaders"> ({{ enabledHeaders }})</span>
            </Tab>
            <Tab value="body">Body</Tab>
          </TabList>
          <TabPanels class="px-3 pb-3">
            <TabPanel value="params">
              <HTTPKeyValueEditor
                :rows="params"
                noun="param"
                @update:rows="request.setParams"
              />
            </TabPanel>
            <TabPanel value="headers">
              <HTTPKeyValueEditor
                :rows="headers"
                noun="header"
                key-placeholder="Header"
                @update:rows="request.setHeaders"
              />
            </TabPanel>
            <TabPanel value="body" class="flex h-full min-h-0 flex-col">
              <p
                v-if="!hasBody"
                class="mb-2 text-xs text-surface-500 dark:text-surface-400"
              >
                {{ method }} requests are sent without a body.
              </p>
              <CodeTextEditor
                v-model:value="body"
                class="min-h-48 flex-1"
                :language="requestLanguage"
                :disabled="!hasBody"
                aria-label="Request body"
              />
            </TabPanel>
          </TabPanels>
        </Tabs>
      </section>

      <HTTPResponseView
        :result="result"
        :loading="loading"
        :error="responseError"
        :cancelled="cancelled"
        @retry="send"
      />
    </div>
  </div>
</template>
