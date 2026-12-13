<script setup lang="ts">
import { isSaveCancelled } from "../../shared/usePrivilegedSave";
import { computed, ref, toRef } from "vue";
import Button from "primevue/button";
import Column from "primevue/column";
import DataTable from "primevue/datatable";
import InputText from "primevue/inputtext";
import { useToast } from "primevue/usetoast";
import type { ResolveContext } from "@/api/dataSource";
import AppIcon from "@/components/AppIcon.vue";
import { useConfirmAction } from "@/composables/useConfirmAction";
import PanelError from "../../shared/PanelError.vue";
import KVMemberDialog from "./KVMemberDialog.vue";
import type { KVMember } from "./types";
import {
  useKVMembers,
  type KVMemberEdit,
  type KVMemberRoutes,
} from "./useKVMembers";

const props = defineProps<{
  connectionId: string;
  ctx: ResolveContext;
  routes: KVMemberRoutes;
  keyParams: Record<string, string>;
  type: string;
  writable: boolean;
  guard?: (routeId: string) => Promise<void>;
}>();
const emit = defineEmits<{ changed: [] }>();

const toast = useToast();
const { confirmDanger } = useConfirmAction();
const members = useKVMembers({
  connectionId: () => props.connectionId,
  ctx: () => props.ctx,
  routes: toRef(props, "routes"),
  keyParams: toRef(props, "keyParams"),
  type: toRef(props, "type"),
  guard: (routeId) => props.guard?.(routeId) ?? Promise.resolve(),
});
const { items, loading, loadingMore, error, match, hasMore, countLabel } =
  members;

const dialogOpen = ref(false);
const editing = ref<KVMember | null>(null);
const saving = ref(false);

const isList = computed(() => props.type === "list");
const canMatch = computed(() => !isList.value);
const canWrite = computed(() => props.writable && !!props.routes.write);
const canDelete = computed(() => props.writable && !!props.routes.remove);
const memberHeader = computed(() =>
  props.type === "hash" ? "Field" : isList.value ? "Value" : "Member",
);

function text(value: string | undefined, encoding?: string): string {
  if (value == null) return "";
  if (encoding !== "base64") return value;
  return [...atob(value)]
    .map((c) => {
      const code = c.charCodeAt(0);
      return code >= 0x20 && code < 0x7f && c !== "\\"
        ? c
        : `\\x${code.toString(16).padStart(2, "0")}`;
    })
    .join("");
}

function label(m: KVMember): string {
  return text(m.member, m.memberEncoding);
}

// Binary text cannot round-trip through a text field; such members can only
// be deleted here.
function editable(m: KVMember): boolean {
  return !m.memberEncoding && !m.valueEncoding;
}

function openEdit(m: KVMember | null): void {
  editing.value = m;
  dialogOpen.value = true;
}

function fail(summary: string, e: unknown): void {
  if (isSaveCancelled(e)) return;
  toast.add({
    severity: "error",
    summary,
    detail: e instanceof Error ? e.message : String(e),
    life: 4000,
  });
}

async function save(edit: KVMemberEdit): Promise<void> {
  saving.value = true;
  try {
    await members.save(edit, editing.value);
    dialogOpen.value = false;
    toast.add({ severity: "success", summary: "Member saved", life: 2200 });
    emit("changed");
  } catch (e) {
    fail("Could not save member", e);
  } finally {
    saving.value = false;
  }
}

function confirmRemove(m: KVMember): void {
  confirmDanger({
    header: isList.value ? "Delete item?" : "Delete member?",
    message: `Delete "${label(m)}"? This cannot be undone.`,
    accept: async () => {
      try {
        await members.remove(m);
        toast.add({
          severity: "success",
          summary: "Member deleted",
          life: 2200,
        });
        emit("changed");
      } catch (e) {
        fail("Could not delete member", e);
      }
    },
  });
}
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col gap-2">
    <div class="flex flex-wrap items-center gap-2">
      <InputText
        v-if="canMatch"
        v-model="match"
        size="small"
        placeholder="Filter members (pattern, e.g. user:*)"
        aria-label="Filter members"
        class="min-w-0 flex-1 basis-48"
      />
      <span
        class="text-xs text-muted-color tabular-nums"
        :class="canMatch ? '' : 'flex-1'"
        aria-live="polite"
        >{{ countLabel }}</span
      >
      <Button
        v-if="canWrite"
        type="button"
        size="small"
        severity="secondary"
        :label="isList ? 'Append' : 'Add'"
        :aria-label="isList ? 'Append item' : 'Add member'"
        @click="openEdit(null)"
      >
        <template #icon>
          <AppIcon :icon="{ type: 'lucide', value: 'plus' }" :size="14" />
        </template>
      </Button>
    </div>

    <PanelError
      v-if="error"
      :message="error"
      retryable
      @retry="members.reload"
    />
    <DataTable
      :value="items"
      :loading="loading"
      scrollable
      scroll-height="flex"
      size="small"
      class="min-h-0 flex-1"
      :data-key="isList ? 'index' : 'member'"
    >
      <Column v-if="isList" field="index" header="#" style="width: 4rem" />
      <Column :header="memberHeader">
        <template #body="{ data }">
          <span class="font-mono text-xs break-all">{{ label(data) }}</span>
        </template>
      </Column>
      <Column v-if="type === 'hash'" header="Value">
        <template #body="{ data }">
          <span class="font-mono text-xs break-all">{{
            text(data.value, data.valueEncoding)
          }}</span>
        </template>
      </Column>
      <Column
        v-if="type === 'zset'"
        field="score"
        header="Score"
        style="width: 8rem"
      />
      <Column v-if="canWrite || canDelete" style="width: 6rem">
        <template #body="{ data }">
          <div class="flex justify-end gap-1">
            <Button
              v-if="canWrite"
              type="button"
              text
              rounded
              size="small"
              severity="secondary"
              :disabled="!editable(data)"
              :aria-label="`Edit ${label(data)}`"
              :title="
                editable(data) ? 'Edit' : 'Binary data can only be deleted here'
              "
              @click="openEdit(data)"
            >
              <template #icon>
                <AppIcon
                  :icon="{ type: 'lucide', value: 'pencil' }"
                  :size="14"
                />
              </template>
            </Button>
            <Button
              v-if="canDelete"
              type="button"
              text
              rounded
              size="small"
              severity="danger"
              :aria-label="`Delete ${label(data)}`"
              title="Delete"
              @click="confirmRemove(data)"
            >
              <template #icon>
                <AppIcon
                  :icon="{ type: 'lucide', value: 'trash-2' }"
                  :size="14"
                />
              </template>
            </Button>
          </div>
        </template>
      </Column>
      <template #empty>
        {{ match ? "No members match." : "No members." }}
      </template>
    </DataTable>
    <Button
      v-if="hasMore"
      type="button"
      text
      size="small"
      class="self-center"
      :label="loadingMore ? 'Loading…' : 'Load more'"
      aria-label="Load more members"
      :disabled="loadingMore || loading"
      @click="members.loadMore"
    />

    <KVMemberDialog
      v-model:visible="dialogOpen"
      :type="type"
      :member="editing"
      :saving="saving"
      @save="save"
    />
  </div>
</template>
