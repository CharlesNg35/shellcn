import { defineStore } from "pinia";
import { ref } from "vue";

// The app-level connection form: anything outside a workspace (sidebar menu,
// command palette, home) opens create/edit through here.
export const useConnectionDialogsStore = defineStore(
  "connectionDialogs",
  () => {
    const visible = ref(false);
    const editId = ref<string | null>(null);
    const protocol = ref<string | null>(null);

    function openCreate(preset: string | null = null): void {
      editId.value = null;
      protocol.value = preset;
      visible.value = true;
    }

    function openEdit(id: string): void {
      editId.value = id;
      protocol.value = null;
      visible.value = true;
    }

    function close(): void {
      visible.value = false;
    }

    // settingsRequest asks the open workspace of a connection to show where
    // an administrator sets its admin-only settings.
    const settingsRequest = ref<{ id: string; at: number } | null>(null);
    function openAdminSettings(id: string): void {
      settingsRequest.value = { id, at: Date.now() };
    }

    return {
      visible,
      editId,
      protocol,
      openCreate,
      openEdit,
      close,
      settingsRequest,
      openAdminSettings,
    };
  },
);
