<script setup lang="ts">
import { onMounted } from "vue";
import SkeletonList from "@/components/SkeletonList.vue";
import type { FileDetailRow, FileDetailSection } from "@/types/projection";
import { formatDate } from "./fileTypes";
import PanelError from "../shared/PanelError.vue";
import { useRouteJSON } from "./composables/useRouteJSON";

// Protocol facts the backend reports for one entry, fetched when shown.
const props = defineProps<{ url: string }>();
const req = useRouteJSON<{ sections?: FileDetailSection[] }>();

function shown(row: FileDetailRow): string {
  return row.time ? formatDate(row.value) : row.value;
}

function load(): void {
  void req.load(props.url);
}
onMounted(load);
</script>

<template>
  <div
    class="flex flex-col gap-4"
    aria-live="polite"
    :aria-busy="req.loading.value"
    data-test="file-details"
  >
    <SkeletonList v-if="req.loading.value" :rows="4" class="!p-0" />
    <PanelError
      v-else-if="req.error.value"
      :message="`Details are unavailable: ${req.error.value}`"
      retryable
      class="!py-4"
      @retry="load"
    />
    <template v-else>
      <section
        v-for="section in req.data.value?.sections ?? []"
        :key="section.title"
        class="space-y-1.5"
      >
        <h3 class="text-xs font-medium text-muted-color uppercase">
          {{ section.title }}
        </h3>
        <dl class="grid grid-cols-[8.5rem_1fr] gap-x-3 gap-y-1.5 text-sm">
          <template v-for="row in section.rows" :key="row.label">
            <dt class="text-muted-color">{{ row.label }}</dt>
            <dd
              class="min-w-0 text-surface-900 dark:text-surface-50"
              :class="
                row.mono
                  ? 'font-mono text-xs leading-5 break-all'
                  : 'break-words'
              "
            >
              <time v-if="row.time" :datetime="row.value">{{
                shown(row)
              }}</time>
              <template v-else>{{ row.value }}</template>
            </dd>
          </template>
        </dl>
      </section>
    </template>
  </div>
</template>
