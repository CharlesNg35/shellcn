import { defineStore } from "pinia";
import { ref } from "vue";

// The app-level connection form: anything outside a workspace (sidebar menu,
// command palette, home) opens create/edit through here.
export const useConnectionDialogsStore = defineStore(
  "connectionDialogs",
  () => {
    const visible = ref(false);
    const editId = ref<string | null>(null);

    function openCreate(): void {
      editId.value = null;
      visible.value = true;
    }

    function openEdit(id: string): void {
      editId.value = id;
      visible.value = true;
    }

    function close(): void {
      visible.value = false;
    }

    return { visible, editId, openCreate, openEdit, close };
  },
);
