<script setup lang="ts">
import { computed, ref } from "vue";
import Badge from "primevue/badge";
import Button from "primevue/button";
import Menu from "primevue/menu";
import type { MenuItem } from "primevue/menuitem";
import Tag from "primevue/tag";
import AppIcon from "@/components/AppIcon.vue";
import { formatDurationSeconds } from "@/lib/format";
import type { KVPanelConfig } from "@/types/projection";
import { keyLabel } from "../kvValue";
import type { KVDetail, KVEntry } from "./types";
import type { useKVKeyOps } from "./useKVKeyOps";

const props = defineProps<{
  config?: KVPanelConfig;
  selected: KVEntry | null;
  detail: KVDetail | null;
  keyOps: ReturnType<typeof useKVKeyOps>;
  canWrite: boolean;
  writable: boolean;
  canDelete: boolean;
  readOnlyConnection: string;
  readOnlyReason: string;
  showsMembers: boolean;
  dirty: boolean;
  busy: boolean;
  loadingDetail: boolean;
}>();
const emit = defineEmits<{
  save: [];
  delete: [];
  rename: [];
  expiry: [];
}>();

const keyMenu = ref<InstanceType<typeof Menu> | null>(null);
const keyMenuItems = computed<MenuItem[]>(() => [
  {
    label: "Set expiry…",
    icon: "timer",
    visible: Boolean(props.keyOps.expireRoute.value),
    command: () => emit("expiry"),
  },
  {
    label: "Rename…",
    icon: "pencil",
    visible:
      Boolean(props.keyOps.renameRoute.value) && !props.selected?.keyEncoding,
    command: () => emit("rename"),
  },
  {
    label: "Duplicate…",
    icon: "copy",
    visible:
      Boolean(props.keyOps.copyRoute.value) && !props.selected?.keyEncoding,
    command: () => props.keyOps.openName("duplicate"),
  },
]);
const hasKeyMenu = computed(() =>
  keyMenuItems.value.some((item) => item.visible),
);
</script>

<template>
  <div
    class="flex flex-wrap items-center justify-between gap-3 border-b border-surface-200 px-4 py-3 dark:border-surface-800"
  >
    <div class="min-w-0 flex-1">
      <p class="truncate font-medium text-surface-900 dark:text-surface-0">
        {{ selected ? keyLabel(selected) : "No key selected" }}
      </p>
      <p v-if="selected && detail" class="text-xs text-surface-400">
        {{ detail.type || "string" }}
        <span v-if="detail.ttl != null && detail.ttl > 0">
          · expires in {{ formatDurationSeconds(detail.ttl) }}</span
        >
        <span v-else-if="config?.expireRouteId || detail.ttl != null">
          · no expiry</span
        >
      </p>
    </div>
    <div v-if="canWrite && selected" class="flex shrink-0 items-center gap-2">
      <Tag
        v-if="readOnlyConnection"
        severity="secondary"
        :title="readOnlyConnection"
        role="note"
        :aria-label="readOnlyConnection"
      >
        <AppIcon :icon="{ type: 'lucide', value: 'lock' }" :size="12" />
        Read-only
      </Tag>
      <Badge v-if="dirty" value="Unsaved" severity="warn" aria-live="polite" />
      <Button
        v-if="hasKeyMenu"
        type="button"
        severity="secondary"
        outlined
        aria-label="Key actions"
        aria-haspopup="true"
        title="Expiry, rename and duplicate"
        :disabled="busy || keyOps.busy.value || !detail"
        @click="keyMenu?.toggle($event)"
      >
        <template #icon>
          <AppIcon :icon="{ type: 'lucide', value: 'ellipsis' }" :size="15" />
        </template>
      </Button>
      <Menu ref="keyMenu" :model="keyMenuItems" popup>
        <template #itemicon="{ item }">
          <AppIcon
            v-if="typeof item.icon === 'string'"
            :icon="{ type: 'lucide', value: item.icon }"
            :size="14"
            class="mr-2 shrink-0"
          />
        </template>
      </Menu>
      <Button
        v-if="config?.deleteRouteId"
        type="button"
        label="Delete"
        severity="danger"
        outlined
        :disabled="busy || !canDelete"
        @click="emit('delete')"
      />
      <Button
        v-if="
          writable && config?.writeRouteId && !readOnlyReason && !showsMembers
        "
        type="button"
        label="Save"
        :loading="busy"
        :disabled="busy || loadingDetail || !detail || !dirty"
        @click="emit('save')"
      />
    </div>
  </div>
</template>
