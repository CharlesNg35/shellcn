<script setup lang="ts">
import { computed, useTemplateRef } from "vue";
import { useLocalStorage } from "@vueuse/core";
import Button from "primevue/button";
import VirtualScroller from "primevue/virtualscroller";
import AppIcon from "@/components/AppIcon.vue";
import FileTransferRow from "./FileTransferRow.vue";
import { useTransferStore } from "./useTransferStore";
import { useToastClearance } from "@/composables/useToastClearance";
import { isActive, TransferState, type Transfer } from "./types";
import { useTransferRate } from "./useTransferRate";

const ROW_HEIGHT = 44;

const props = defineProps<{ connectionId: string }>();
const store = useTransferStore();
const expanded = useLocalStorage("shellcn.files.transfersOpen", true);
useToastClearance(useTemplateRef<HTMLElement>("tray"));

// Newest first, so what was just started is on top.
const items = computed(() => store.forConnection(props.connectionId).reverse());
const counts = computed(() => {
  const c = {
    active: 0,
    queued: 0,
    conflicts: 0,
    keepBoth: 0,
    failed: 0,
    cancelled: 0,
    done: 0,
  };
  for (const t of items.value) {
    if (t.state === TransferState.Queued) c.queued += 1;
    if (isActive(t)) c.active += 1;
    if (t.state === TransferState.Conflict) c.conflicts += 1;
    if (t.state === TransferState.Conflict && t.keepBoth) c.keepBoth += 1;
    if (t.state === TransferState.Failed) c.failed += 1;
    if (t.state === TransferState.Done) c.done += 1;
    if (t.state === TransferState.Cancelled) c.cancelled += 1;
  }
  return c;
});
const finished = computed(() => items.value.length - counts.value.active);

const summary = computed(() => {
  const c = counts.value;
  const parts: string[] = [];
  if (c.active) {
    const moving = c.active - c.queued;
    parts.push(`${moving} in progress`);
    if (c.queued) parts.push(`${c.queued} waiting`);
  }
  if (c.conflicts)
    parts.push(
      `${c.conflicts} already ${c.conflicts === 1 ? "exists" : "exist"}`,
    );
  if (c.failed) parts.push(`${c.failed} failed`);
  if (c.cancelled) parts.push(`${c.cancelled} cancelled`);
  if (!c.active && c.done) parts.push(`${c.done} done`);
  return parts.join(" · ");
});

const rate = useTransferRate(items);
const live = computed(() =>
  counts.value.active
    ? [
        rate.percent.value ? `${rate.percent.value}%` : "",
        rate.speed.value,
        rate.eta.value,
      ]
        .filter(Boolean)
        .join(" · ")
    : "",
);
</script>

<template>
  <section
    v-if="items.length"
    ref="tray"
    :class="
      expanded
        ? 'shrink-0 border-t border-surface-200 bg-surface-0 dark:border-surface-800 dark:bg-surface-900'
        : 'shrink-0'
    "
    aria-label="Transfers"
  >
    <header v-if="expanded" class="flex items-center gap-2 px-3 py-1.5">
      <Button
        type="button"
        text
        severity="secondary"
        size="small"
        aria-expanded="true"
        aria-controls="file-transfer-list"
        aria-label="Hide transfers"
        @click="expanded = false"
      >
        <AppIcon :icon="{ type: 'lucide', value: 'chevron-down' }" :size="15" />
      </Button>
      <AppIcon
        :icon="{ type: 'lucide', value: 'arrow-up-down' }"
        :size="14"
        class="shrink-0 text-surface-400"
      />
      <h3 class="text-xs font-semibold text-surface-700 dark:text-surface-200">
        Transfers
      </h3>
      <p
        class="min-w-0 flex-1 truncate text-xs text-surface-500 dark:text-surface-400"
        role="status"
        aria-live="polite"
      >
        {{ summary }}
        <span v-if="live" class="tabular-nums"> · {{ live }}</span>
      </p>
      <Button
        v-if="counts.conflicts"
        type="button"
        size="small"
        severity="warn"
        outlined
        :label="counts.conflicts === 1 ? 'Replace' : 'Replace all'"
        @click="store.replaceAll(connectionId)"
      />
      <Button
        v-if="counts.conflicts && counts.keepBoth === counts.conflicts"
        type="button"
        size="small"
        severity="secondary"
        outlined
        :label="counts.conflicts === 1 ? 'Keep both' : 'Keep all'"
        @click="store.keepBothAll(connectionId)"
      />
      <Button
        v-if="counts.active"
        type="button"
        size="small"
        text
        severity="secondary"
        label="Cancel all"
        @click="store.cancelAll(connectionId)"
      />
      <Button
        v-if="finished"
        type="button"
        size="small"
        text
        severity="secondary"
        label="Clear finished"
        @click="store.clearFinished(connectionId)"
      />
    </header>
    <div v-else class="flex justify-end px-3 py-1">
      <Button
        type="button"
        size="small"
        severity="secondary"
        rounded
        aria-expanded="false"
        aria-controls="file-transfer-list"
        :aria-label="`Show transfers: ${summary}${live ? ` · ${live}` : ''}`"
        :pt="{ root: 'gap-1.5 px-3 py-1 text-xs' }"
        @click="expanded = true"
      >
        <AppIcon
          :icon="{
            type: 'lucide',
            value: counts.active ? 'loader-circle' : 'arrow-up-down',
          }"
          :size="13"
          :class="
            counts.active ? 'animate-spin motion-reduce:animate-none' : ''
          "
        />
        <span class="tabular-nums" role="status" aria-live="polite">
          {{ live || summary }}
        </span>
      </Button>
    </div>
    <div
      v-show="expanded"
      id="file-transfer-list"
      class="max-h-48 overflow-y-auto border-t border-surface-100 dark:border-surface-800"
    >
      <VirtualScroller
        :items="items"
        :item-size="ROW_HEIGHT"
        :disabled="items.length <= 30"
        scroll-height="12rem"
      >
        <template
          #content="{ items: rows, styleClass, contentRef, contentStyle }"
        >
          <ul
            :ref="contentRef"
            :class="[
              styleClass,
              'divide-y divide-surface-100 dark:divide-surface-800/70',
            ]"
            :style="contentStyle"
            aria-label="Transfer list"
          >
            <FileTransferRow
              v-for="t in rows as Transfer[]"
              :key="t.id"
              :transfer="t"
              :style="{ height: `${ROW_HEIGHT}px` }"
              @cancel="store.cancel(t.id)"
              @retry="store.retry(t.id)"
              @replace="store.replace(t.id)"
              @keep-both="store.keepBoth(t.id)"
              @remove="store.remove(t.id)"
            />
          </ul>
        </template>
      </VirtualScroller>
    </div>
  </section>
</template>
