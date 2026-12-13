<script setup lang="ts">
import Button from "primevue/button";
import Dialog from "primevue/dialog";

defineProps<{ message: string; executeLabel: string }>();
const visible = defineModel<boolean>("visible", { required: true });
const emit = defineEmits<{ confirm: [] }>();
</script>

<template>
  <Dialog v-model:visible="visible" modal header="Confirm execution">
    <p class="mb-4 text-sm text-muted-color" role="alert">
      {{ message }}
    </p>
    <div class="flex justify-end gap-2">
      <Button type="button" severity="secondary" @click="visible = false">
        Cancel
      </Button>
      <Button type="button" severity="danger" @click="emit('confirm')">
        {{ executeLabel }}
      </Button>
    </div>
  </Dialog>
</template>
