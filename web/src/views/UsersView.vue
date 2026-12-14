<script setup lang="ts">
import { computed, onMounted, ref, watch } from "vue";
import { useRouter } from "vue-router";
import Tabs from "primevue/tabs";
import TabList from "primevue/tablist";
import Tab from "primevue/tab";
import TabPanels from "primevue/tabpanels";
import TabPanel from "primevue/tabpanel";
import DataTable from "primevue/datatable";
import Column from "primevue/column";
import Button from "primevue/button";
import { adminUsersApi } from "../api/admin";
import { invitationsApi } from "../api/invitations";
import { useAuthStore } from "../stores/auth";
import { PAGE_SIZES, useDefaultPageSize } from "../stores/preferences";
import { useNotify } from "../composables/useNotify";
import { useConfirmAction } from "../composables/useConfirmAction";
import AppIcon from "../components/AppIcon.vue";
import AppBreadcrumb from "../components/AppBreadcrumb.vue";
import AppPage from "../components/AppPage.vue";
import UserFormDialog from "../components/UserFormDialog.vue";
import InviteDialog from "../components/InviteDialog.vue";
import { Role } from "../constants/roles";
import type { AdminUser, InvitationSummary } from "../types/projection";

const auth = useAuthStore();
const notify = useNotify();
const router = useRouter();
const { confirmDanger, confirmAction } = useConfirmAction();

const crumbs = [
  { label: "Settings", to: { name: "settings" } },
  { label: "Users" },
];

// The directory endpoints return the whole set, so pagination is what bounds the
// mounted rows: an enterprise directory would otherwise render in full on open.
const pageSize = useDefaultPageSize();
const pageSizeOptions = [...PAGE_SIZES];

const tab = ref("users");
const users = ref<AdminUser[]>([]);
const invitations = ref<InvitationSummary[]>([]);
const usersPaginated = computed(() => users.value.length > pageSize.value);
const invitationsPaginated = computed(
  () => invitations.value.length > pageSize.value,
);

const showUserForm = ref(false);
const editingUser = ref<AdminUser | null>(null);
const showInvite = ref(false);

async function loadUsers(): Promise<void> {
  users.value = await adminUsersApi.list();
}
let invitationsLoaded = false;
async function loadInvitations(): Promise<void> {
  invitations.value = await invitationsApi.list();
  invitationsLoaded = true;
}
onMounted(() => {
  void loadUsers();
});
// Invitations load the first time their tab is opened, not on every visit.
watch(
  tab,
  (value) => {
    if (value === "invitations" && !invitationsLoaded) void loadInvitations();
  },
  { immediate: true },
);

// You manage your own account from your profile, and the root admin is immutable
// here (it also uses its profile). Root edits any other user; a regular admin edits
// only non-admin users. The backend enforces all of this too.
function canEdit(u: AdminUser): boolean {
  if (u.protected || u.id === auth.user?.id) return false;
  if (auth.user?.protected) return true;
  return !u.roles.includes(Role.Admin);
}

function viewUser(u: AdminUser): void {
  void router.push({ name: "user-detail", params: { id: u.id } });
}

// Mirrors the backend rule: never the protected root, never yourself, and only
// the root admin may manage another admin.
function canManageActive(u: AdminUser): boolean {
  if (u.protected || u.id === auth.user?.id) return false;
  if (u.roles.includes(Role.Admin) && !auth.user?.protected) return false;
  return true;
}

async function setActive(u: AdminUser, active: boolean): Promise<void> {
  try {
    if (active) await adminUsersApi.activate(u.id);
    else await adminUsersApi.deactivate(u.id);
    notify.success(
      active ? "Account activated" : "Account deactivated",
      u.username,
    );
    await loadUsers();
  } catch (e) {
    notify.error("Could not update account", (e as Error).message);
  }
}

function askUnlockLogin(u: AdminUser): void {
  confirmAction({
    header: "Unlock sign-in",
    message: `Let "${u.username}" try a password again now? Sign-in was locked after repeated failed passwords.`,
    acceptLabel: "Unlock",
    accept: () => unlockLogin(u),
  });
}

async function unlockLogin(u: AdminUser): Promise<void> {
  try {
    await adminUsersApi.unlockLogin(u.id);
    notify.success("Sign-in unlocked", u.username);
    await loadUsers();
  } catch (e) {
    notify.error("Could not unlock sign-in", (e as Error).message);
  }
}

function askDeactivate(u: AdminUser): void {
  confirmDanger({
    header: "Deactivate user",
    message: `Deactivate "${u.username}"? They won't be able to sign in until reactivated.`,
    acceptLabel: "Deactivate",
    accept: () => setActive(u, false),
  });
}

function openCreate(): void {
  editingUser.value = null;
  showUserForm.value = true;
}
function openEdit(u: AdminUser): void {
  editingUser.value = u;
  showUserForm.value = true;
}

function askRevoke(inv: InvitationSummary): void {
  confirmDanger({
    header: "Revoke invitation",
    message: `Revoke the invitation for “${inv.email}”?`,
    acceptLabel: "Revoke",
    accept: () => revokeInvite(inv),
  });
}

async function revokeInvite(inv: InvitationSummary): Promise<void> {
  await invitationsApi.remove(inv.id);
  notify.success("Invitation revoked");
  await loadInvitations();
}
</script>

<template>
  <AppPage>
    <AppBreadcrumb :items="crumbs" />

    <Tabs
      :value="tab"
      scrollable
      :pt="{ root: 'flex min-h-0 min-w-0 flex-1 flex-col' }"
      @update:value="tab = String($event)"
    >
      <TabList>
        <Tab value="users">
          <AppIcon :icon="{ type: 'lucide', value: 'users' }" :size="14" />
          Users
        </Tab>
        <Tab value="invitations">
          <AppIcon :icon="{ type: 'lucide', value: 'mail' }" :size="14" />
          Invitations
        </Tab>
      </TabList>
      <TabPanels>
        <TabPanel value="users" class="flex h-full flex-col">
          <div class="mb-3 flex shrink-0 justify-end">
            <Button type="button" @click="openCreate">
              <AppIcon :icon="{ type: 'lucide', value: 'plus' }" :size="15" />
              New user
            </Button>
          </div>
          <div class="min-h-0 flex-1">
            <DataTable
              :value="users"
              :paginator="usersPaginated"
              :rows="pageSize"
              :rows-per-page-options="pageSizeOptions"
              scrollable
              scroll-height="flex"
              @row-click="viewUser($event.data as AdminUser)"
            >
              <Column field="username" header="Username">
                <template #body="{ data }">
                  <span class="flex items-center gap-1.5">
                    {{ (data as AdminUser).username }}
                    <span
                      v-if="(data as AdminUser).protected"
                      class="rounded bg-primary-50 px-1.5 py-0.5 text-xs text-primary-600 dark:bg-primary-950/40 dark:text-primary-300"
                      >root</span
                    >
                  </span>
                </template>
              </Column>
              <Column field="email" header="Email">
                <template #body="{ data }">
                  {{ (data as AdminUser).email || "—" }}
                </template>
              </Column>
              <Column header="Roles">
                <template #body="{ data }">
                  <span class="text-muted-color capitalize">{{
                    (data as AdminUser).roles.join(", ")
                  }}</span>
                </template>
              </Column>
              <Column header="Status">
                <template #body="{ data }">
                  <span
                    :class="
                      (data as AdminUser).disabled
                        ? 'text-amber-700 dark:text-amber-400'
                        : 'text-emerald-700 dark:text-emerald-400'
                    "
                  >
                    {{
                      (data as AdminUser).disabled ? "Deactivated" : "Active"
                    }}
                  </span>
                  <span
                    v-if="(data as AdminUser).loginLocked"
                    class="ml-2 text-amber-700 dark:text-amber-400"
                    >· Sign-in locked</span
                  >
                </template>
              </Column>
              <Column header="" :pt="{ bodyCell: 'text-right' }">
                <template #body="{ data }">
                  <div class="flex items-center justify-end gap-1">
                    <Button
                      v-if="(data as AdminUser).loginLocked"
                      text
                      rounded
                      severity="secondary"
                      size="small"
                      title="Unlock sign-in"
                      :aria-label="`Unlock sign-in for ${(data as AdminUser).username}`"
                      @click.stop="askUnlockLogin(data as AdminUser)"
                    >
                      <AppIcon
                        :icon="{ type: 'lucide', value: 'lock-open' }"
                        :size="16"
                      />
                    </Button>
                    <Button
                      v-if="
                        canManageActive(data as AdminUser) &&
                        (data as AdminUser).disabled
                      "
                      text
                      rounded
                      severity="secondary"
                      size="small"
                      title="Activate"
                      :aria-label="`Activate ${(data as AdminUser).username}`"
                      @click.stop="setActive(data as AdminUser, true)"
                    >
                      <AppIcon
                        :icon="{ type: 'lucide', value: 'user-check' }"
                        :size="16"
                      />
                    </Button>
                    <Button
                      v-else-if="canManageActive(data as AdminUser)"
                      text
                      rounded
                      severity="danger"
                      size="small"
                      title="Deactivate"
                      :aria-label="`Deactivate ${(data as AdminUser).username}`"
                      @click.stop="askDeactivate(data as AdminUser)"
                    >
                      <AppIcon
                        :icon="{ type: 'lucide', value: 'user-x' }"
                        :size="16"
                      />
                    </Button>
                    <Button
                      text
                      rounded
                      severity="secondary"
                      size="small"
                      title="View details"
                      :aria-label="`View ${(data as AdminUser).username}`"
                      @click.stop="viewUser(data as AdminUser)"
                    >
                      <AppIcon
                        :icon="{ type: 'lucide', value: 'arrow-right' }"
                        :size="16"
                      />
                    </Button>
                    <Button
                      v-if="canEdit(data as AdminUser)"
                      text
                      rounded
                      severity="secondary"
                      size="small"
                      title="Edit"
                      :aria-label="`Edit ${(data as AdminUser).username}`"
                      @click.stop="openEdit(data as AdminUser)"
                    >
                      <AppIcon
                        :icon="{ type: 'lucide', value: 'pencil' }"
                        :size="16"
                      />
                    </Button>
                  </div>
                </template>
              </Column>
              <template #empty>No users.</template>
            </DataTable>
          </div>
        </TabPanel>

        <TabPanel value="invitations" class="flex h-full flex-col">
          <div class="mb-3 flex shrink-0 justify-end">
            <Button type="button" @click="showInvite = true">
              <AppIcon :icon="{ type: 'lucide', value: 'plus' }" :size="15" />
              Invite user
            </Button>
          </div>
          <div class="min-h-0 flex-1">
            <DataTable
              :value="invitations"
              :paginator="invitationsPaginated"
              :rows="pageSize"
              :rows-per-page-options="pageSizeOptions"
              scrollable
              scroll-height="flex"
            >
              <Column field="email" header="Email" />
              <Column header="Role">
                <template #body="{ data }">
                  <span class="text-muted-color capitalize">{{
                    (data as InvitationSummary).role
                  }}</span>
                </template>
              </Column>
              <Column header="Status">
                <template #body="{ data }">
                  <span class="capitalize">{{
                    (data as InvitationSummary).status
                  }}</span>
                </template>
              </Column>
              <Column header="Expires">
                <template #body="{ data }">
                  {{
                    new Date(
                      (data as InvitationSummary).expiresAt,
                    ).toLocaleDateString()
                  }}
                </template>
              </Column>
              <Column header="" :pt="{ bodyCell: 'text-right' }">
                <template #body="{ data }">
                  <Button
                    v-if="(data as InvitationSummary).status === 'pending'"
                    text
                    rounded
                    severity="danger"
                    size="small"
                    title="Revoke"
                    :aria-label="`Revoke ${(data as InvitationSummary).email}`"
                    @click="askRevoke(data as InvitationSummary)"
                  >
                    <AppIcon
                      :icon="{ type: 'lucide', value: 'x' }"
                      :size="16"
                    />
                  </Button>
                </template>
              </Column>
              <template #empty>No invitations.</template>
            </DataTable>
          </div>
        </TabPanel>
      </TabPanels>
    </Tabs>

    <UserFormDialog
      v-model:visible="showUserForm"
      :user="editingUser"
      @saved="loadUsers"
    />
    <InviteDialog v-model:visible="showInvite" @created="loadInvitations" />
  </AppPage>
</template>
