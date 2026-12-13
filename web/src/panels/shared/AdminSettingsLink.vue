<script setup lang="ts">
import { computed } from "vue";
import Button from "primevue/button";
import AppIcon from "@/components/AppIcon.vue";
import { useAuthStore } from "@/stores/auth";
import { useConnectionsStore } from "@/stores/connections";
import { useConnectionDialogsStore } from "@/stores/connectionDialogs";

const props = defineProps<{ connectionId: string }>();
const auth = useAuthStore();
const conns = useConnectionsStore();
const dialogs = useConnectionDialogsStore();

const allowed = computed(() => {
  const conn = conns.byId(props.connectionId);
  return Boolean(
    auth.isAdmin && conn && (conn.canAdminSettings || conn.canManage),
  );
});
</script>

<template>
  <Button
    v-if="allowed"
    size="small"
    severity="secondary"
    outlined
    data-test="open-admin-settings"
    @click="dialogs.openAdminSettings(connectionId)"
  >
    <AppIcon :icon="{ type: 'lucide', value: 'shield-check' }" :size="14" />
    Open admin settings
  </Button>
</template>
