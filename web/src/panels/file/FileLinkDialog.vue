<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { useClipboard } from "@vueuse/core";
import Button from "primevue/button";
import Dialog from "primevue/dialog";
import InputText from "primevue/inputtext";
import Select from "primevue/select";
import { routeURL } from "@/api/dataSource";
import AppIcon from "@/components/AppIcon.vue";
import type { FileEntry, FileLink } from "@/types/projection";
import type { FileFeedback } from "./composables/useFileFeedback";
import type { FileRoutes } from "./composables/useFileRoutes";
import { useRouteJSON } from "./composables/useRouteJSON";
import { formatDate } from "./fileTypes";

const props = defineProps<{
  connectionId: string;
  routes: FileRoutes;
  entry: FileEntry;
  feedback: FileFeedback;
}>();
const visible = defineModel<boolean>("visible", { default: false });

const EXPIRIES = [
  { label: "15 minutes", value: 900 },
  { label: "1 hour", value: 3600 },
  { label: "1 day", value: 86400 },
  { label: "7 days", value: 604800 },
];
const expiry = ref(3600);
const req = useRouteJSON<FileLink>();
const createdAt = ref(0);

watch(visible, (open) => {
  if (!open) return;
  req.reset();
  expiry.value = 3600;
});
watch(expiry, () => req.reset());

const expiresAt = computed(() => {
  const link = req.data.value;
  if (!link) return "";
  return formatDate(
    new Date(createdAt.value + link.expiresIn * 1000).toISOString(),
  );
});

async function create(): Promise<void> {
  const routeId = props.routes.link.value;
  if (!routeId) return;
  createdAt.value = Date.now();
  await req.load(
    routeURL(props.connectionId, routeId, props.routes.ctx.value, {
      ...props.routes.params(props.entry.path),
      expiry: String(expiry.value),
    }),
  );
  if (req.error.value) props.feedback.notifyError(new Error(req.error.value));
}

const { copy } = useClipboard({ legacy: true });
function copyLink(): void {
  const url = req.data.value?.url;
  if (!url) return;
  copy(url).then(
    () => props.feedback.notifySuccess("Link copied."),
    (e) => props.feedback.notifyError(e),
  );
}
</script>

<template>
  <Dialog v-model:visible="visible" modal :header="`Share ${entry.name}`">
    <form
      class="flex w-[30rem] max-w-full flex-col gap-4"
      @submit.prevent="create"
    >
      <p class="text-sm text-muted-color">
        Anyone with the link can download this file until it expires, without
        signing in. ShellCN records that the link was made, not who uses it.
      </p>
      <div class="flex items-end gap-2">
        <label class="flex flex-1 flex-col gap-1 text-sm">
          <span class="text-surface-600 dark:text-surface-300">Expires in</span>
          <Select
            v-model="expiry"
            input-id="file-link-expiry"
            :options="EXPIRIES"
            option-label="label"
            option-value="value"
            :disabled="req.loading.value"
            data-test="file-link-expiry"
          />
        </label>
        <Button
          type="submit"
          :label="req.data.value ? 'Create again' : 'Create link'"
          :loading="req.loading.value"
          data-test="file-link-create"
        />
      </div>
      <div
        v-if="req.data.value"
        class="flex flex-col gap-1.5"
        data-test="file-link-result"
      >
        <div class="flex gap-2">
          <InputText
            :model-value="req.data.value.url"
            readonly
            fluid
            size="small"
            class="font-mono text-xs"
            aria-label="Link"
            @focus="($event.target as HTMLInputElement).select()"
          />
          <Button
            severity="secondary"
            outlined
            size="small"
            aria-label="Copy link"
            data-test="file-link-copy"
            @click="copyLink"
          >
            <AppIcon :icon="{ type: 'lucide', value: 'copy' }" :size="14" />
          </Button>
        </div>
        <p class="text-xs text-muted-color">Expires {{ expiresAt }}.</p>
      </div>
    </form>
  </Dialog>
</template>
