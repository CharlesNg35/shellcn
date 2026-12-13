<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import DataTable from "primevue/datatable";
import Column from "primevue/column";
import Button from "primevue/button";
import { ApiError } from "../api/client";
import { credentialsApi } from "../api/credentials";
import { useAuthStore } from "../stores/auth";
import { PAGE_SIZES, useDefaultPageSize } from "../stores/preferences";
import { useNotify } from "../composables/useNotify";
import AppIcon from "../components/AppIcon.vue";
import AppPage from "../components/AppPage.vue";
import SkeletonList from "../components/SkeletonList.vue";
import CredentialFormDialog from "../components/CredentialFormDialog.vue";
import CredentialProtocolBadges from "../components/CredentialProtocolBadges.vue";
import ShareDialog from "../components/ShareDialog.vue";
import { useConfirmAction } from "../composables/useConfirmAction";
import type {
  CredentialKindInfo,
  CredentialSummary,
} from "../types/projection";

const auth = useAuthStore();
const notify = useNotify();

// The endpoint returns the caller's whole credential set, so pagination is what
// bounds the mounted rows.
const pageSize = useDefaultPageSize();
const pageSizeOptions = [...PAGE_SIZES];

const items = ref<CredentialSummary[]>([]);
const paginated = computed(() => items.value.length > pageSize.value);
const kinds = ref<CredentialKindInfo[]>([]);
const loading = ref(false);
const error = ref<string | null>(null);

const showForm = ref(false);
const editing = ref<CredentialSummary | null>(null);
const showShare = ref(false);
const shareTarget = ref<CredentialSummary | null>(null);
const { confirmDanger } = useConfirmAction();

function canManage(c: CredentialSummary): boolean {
  return c.ownerId === auth.user?.id;
}

function kindInfo(kind: string): CredentialKindInfo | undefined {
  return kinds.value.find((k) => k.kind === kind);
}

function kindLabel(kind: string): string {
  return kindInfo(kind)?.label ?? kind;
}

function summaryLabel(c: CredentialSummary): string {
  const fields = kindInfo(c.kind)?.fields ?? [];
  const values = c.values ?? {};
  const parts = fields
    .filter((field) => field.public && values[field.key])
    .map((field) => `${field.label}: ${values[field.key]}`);
  return parts.length ? parts.join(" · ") : "—";
}

function credentialProtocols(c: CredentialSummary): string[] {
  return kindInfo(c.kind)?.compatibleProtocols ?? c.protocols ?? [];
}

async function load(): Promise<void> {
  loading.value = true;
  error.value = null;
  try {
    const [nextItems, nextKinds] = await Promise.all([
      credentialsApi.list(),
      credentialsApi.kinds(),
    ]);
    items.value = nextItems;
    kinds.value = nextKinds;
  } catch (e) {
    error.value = (e as Error).message;
  } finally {
    loading.value = false;
  }
}
onMounted(load);

function openCreate(): void {
  editing.value = null;
  showForm.value = true;
}
function openEdit(c: CredentialSummary): void {
  editing.value = c;
  showForm.value = true;
}
function openShare(c: CredentialSummary): void {
  shareTarget.value = c;
  showShare.value = true;
}
function openDelete(c: CredentialSummary): void {
  confirmDanger({
    header: "Delete credential",
    message: `Delete “${c.name}”? Connections that reference it must be updated first.`,
    accept: () => onDelete(c),
  });
}

async function onDelete(c: CredentialSummary): Promise<void> {
  try {
    await credentialsApi.remove(c.id);
    notify.success("Credential deleted", c.name);
    await load();
  } catch (e) {
    if (e instanceof ApiError && e.status === 409) {
      notify.error(
        "In use",
        "This credential is still referenced by a connection.",
      );
    }
  }
}

const hasItems = computed(() => items.value.length > 0);
</script>

<template>
  <AppPage>
    <div class="flex items-center justify-between">
      <div>
        <h1 class="text-2xl font-semibold text-surface-900 dark:text-surface-0">
          Credentials
        </h1>
      </div>
      <Button v-if="auth.canCreate" type="button" @click="openCreate">
        <AppIcon :icon="{ type: 'lucide', value: 'plus' }" :size="15" />
        New credential
      </Button>
    </div>

    <p v-if="error" class="text-sm text-red-500">{{ error }}</p>
    <SkeletonList v-else-if="loading && !hasItems" :rows="6" />

    <div
      v-else-if="!hasItems"
      class="flex flex-col items-center gap-3 rounded-lg border border-dashed border-surface-300 py-16 text-center dark:border-surface-700"
    >
      <AppIcon
        :icon="{ type: 'lucide', value: 'key' }"
        :size="28"
        class="text-muted-color"
      />
      <p class="text-muted-color">
        {{
          auth.canCreate
            ? "No credentials yet."
            : "No credentials shared with you yet."
        }}
      </p>
      <Button v-if="auth.canCreate" type="button" @click="openCreate">
        Create your first credential
      </Button>
    </div>

    <DataTable
      v-else
      :value="items"
      :paginator="paginated"
      :rows="pageSize"
      :rows-per-page-options="pageSizeOptions"
      scrollable
      scroll-height="flex"
    >
      <Column field="name" header="Name" />
      <Column header="Kind">
        <template #body="{ data }">
          {{ kindLabel((data as CredentialSummary).kind) }}
        </template>
      </Column>
      <Column header="Summary">
        <template #body="{ data }">
          {{ summaryLabel(data as CredentialSummary) }}
        </template>
      </Column>
      <Column header="Protocols">
        <template #body="{ data }">
          <CredentialProtocolBadges
            :protocols="credentialProtocols(data as CredentialSummary)"
            :max="3"
          />
        </template>
      </Column>
      <Column header="" :pt="{ bodyCell: 'text-right' }">
        <template #body="{ data }">
          <div
            v-if="canManage(data as CredentialSummary)"
            class="flex items-center justify-end gap-1"
          >
            <Button
              text
              rounded
              severity="secondary"
              size="small"
              title="Edit / rotate"
              :aria-label="`Edit ${(data as CredentialSummary).name}`"
              @click="openEdit(data as CredentialSummary)"
            >
              <AppIcon :icon="{ type: 'lucide', value: 'pencil' }" :size="16" />
            </Button>
            <Button
              text
              rounded
              severity="secondary"
              size="small"
              title="Share"
              :aria-label="`Share ${(data as CredentialSummary).name}`"
              @click="openShare(data as CredentialSummary)"
            >
              <AppIcon :icon="{ type: 'lucide', value: 'users' }" :size="16" />
            </Button>
            <Button
              text
              rounded
              severity="danger"
              size="small"
              title="Delete"
              :aria-label="`Delete ${(data as CredentialSummary).name}`"
              @click="openDelete(data as CredentialSummary)"
            >
              <AppIcon :icon="{ type: 'lucide', value: 'trash' }" :size="16" />
            </Button>
          </div>
          <span
            v-else
            class="inline-flex items-center gap-1.5 rounded-full bg-surface-100 px-2 py-0.5 text-xs text-surface-600 dark:bg-surface-800 dark:text-surface-400"
            :title="`Shared by ${(data as CredentialSummary).ownerName || 'another user'}`"
          >
            <AppIcon :icon="{ type: 'lucide', value: 'users' }" :size="12" />
            Shared{{
              (data as CredentialSummary).ownerName
                ? ` · ${(data as CredentialSummary).ownerName}`
                : ""
            }}
          </span>
        </template>
      </Column>
      <template #empty>No credentials.</template>
    </DataTable>

    <CredentialFormDialog
      v-model:visible="showForm"
      :credential="editing"
      @saved="load"
    />
    <ShareDialog
      v-if="shareTarget"
      v-model:visible="showShare"
      resource="credentials"
      :resource-id="shareTarget.id"
      :resource-name="shareTarget.name"
    />
  </AppPage>
</template>
