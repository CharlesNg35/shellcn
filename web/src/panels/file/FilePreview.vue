<script setup lang="ts">
import { computed } from "vue";
import Button from "primevue/button";
import AppAlert from "@/components/AppAlert.vue";
import SkeletonList from "@/components/SkeletonList.vue";
import type { FileContent } from "@/types/projection";
import CodeTextEditor from "../shared/CodeTextEditor.vue";
import PanelError from "../shared/PanelError.vue";
import { formatBytes, languageFor, viewerFor } from "./fileTypes";

const props = withDefaults(
  defineProps<{
    name: string;
    content: FileContent | null;
    streamSrc?: string;
    downloadHref?: string;
    loading?: boolean;
    error?: string | null;
  }>(),
  { streamSrc: "", downloadHref: "", loading: false, error: null },
);

const emit = defineEmits<{ retry: [] }>();

const viewer = computed(() => viewerFor(props.name, props.content?.mime));
const codeLanguage = computed(() => languageFor(props.name));
const truncated = computed(
  () => props.content?.truncated === true && viewer.value === "code",
);
const shownBytes = computed(
  () => new TextEncoder().encode(props.content?.content ?? "").length,
);

const src = computed(() => props.streamSrc || props.content?.url || "");
</script>

<template>
  <div class="flex h-full flex-col">
    <SkeletonList v-if="loading" />
    <PanelError
      v-else-if="error"
      :message="error"
      retryable
      @retry="emit('retry')"
    />

    <template v-else-if="content">
      <AppAlert v-if="truncated" tone="warning" class="m-2 shrink-0">
        <div class="flex flex-wrap items-center gap-x-3 gap-y-2">
          <span class="min-w-0 flex-1">
            Showing the first {{ formatBytes(shownBytes) }} of
            {{ formatBytes(content.size) }}. This file is too large to edit
            inline; download it to view or edit the full file.
          </span>
          <Button
            v-if="downloadHref"
            as="a"
            size="small"
            severity="secondary"
            :href="downloadHref"
            :download="name"
            label="Download full file"
          />
        </div>
      </AppAlert>
      <CodeTextEditor
        v-if="viewer === 'code'"
        class="min-h-0 flex-1"
        :value="content.content ?? ''"
        :language="codeLanguage"
        readonly
        :aria-label="name ? `${name} preview` : 'File preview'"
      />

      <div
        v-else-if="viewer === 'image'"
        class="flex h-full items-center justify-center overflow-auto p-4"
      >
        <img
          :src="src"
          :alt="name"
          class="max-h-full max-w-full object-contain"
        />
      </div>

      <iframe
        v-else-if="viewer === 'pdf'"
        :src="src"
        class="h-full w-full border-0"
        :title="name"
      />

      <div
        v-else-if="viewer === 'audio'"
        class="flex h-full items-center justify-center p-6"
      >
        <audio :src="src" controls />
      </div>

      <div
        v-else-if="viewer === 'video'"
        class="flex h-full items-center justify-center bg-black p-4"
      >
        <video :src="src" controls class="max-h-full max-w-full" />
      </div>

      <div
        v-else
        role="status"
        class="flex h-full flex-col items-center justify-center gap-2 p-6 text-center"
      >
        <p class="text-surface-600 dark:text-surface-300">
          No inline preview for this file.
        </p>
        <p class="text-sm text-surface-400">
          {{ name }} · {{ formatBytes(content.size) }}
        </p>
        <Button
          v-if="src"
          as="a"
          :href="downloadHref || src"
          :download="name"
          label="Download"
        />
      </div>
    </template>

    <div
      v-else
      role="status"
      aria-live="polite"
      class="flex h-full items-center justify-center p-6 text-sm text-surface-400"
    >
      Select a file to preview.
    </div>
  </div>
</template>
