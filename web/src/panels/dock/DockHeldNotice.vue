<script setup lang="ts">
import { computed, ref, useId } from "vue";
import Button from "primevue/button";
import InputText from "primevue/inputtext";
import AppIcon from "@/components/AppIcon.vue";
import type { DockItem } from "@/stores/dock";
import { fieldLabel } from "@/primevue/preset";

const props = defineProps<{ item: DockItem }>();
const emit = defineEmits<{ resume: []; close: [] }>();

const typed = ref("");
const typedId = useId();
const phrase = computed(() =>
  props.item.critical
    ? props.item.resource?.name || props.item.restoreTitle || props.item.title
    : "",
);
const phraseMatches = computed(
  () => !phrase.value || typed.value.trim() === phrase.value,
);

const message = computed(() =>
  props.item.fromResponse
    ? `“${props.item.title}” was opened by an action and cannot be restored after a reload. Run the action again to reopen it.`
    : `“${props.item.title}” was not reconnected automatically because opening it needs your confirmation.`,
);

function resume(): void {
  if (phraseMatches.value) emit("resume");
}
</script>

<template>
  <div
    data-test="dock-held"
    role="status"
    class="flex h-full flex-col items-center justify-center gap-3 px-6 py-6 text-center"
  >
    <AppIcon
      :icon="{ type: 'lucide', value: 'plug-zap' }"
      :size="20"
      class="text-surface-400"
    />
    <p class="max-w-md text-sm text-surface-500 dark:text-surface-400">
      {{ message }}
    </p>
    <div
      v-if="phrase && !item.fromResponse"
      class="flex w-full max-w-xs flex-col gap-1.5 text-left"
    >
      <label :for="typedId" :class="fieldLabel">
        Type <strong class="font-mono select-all">{{ phrase }}</strong> to
        reconnect
      </label>
      <InputText
        :id="typedId"
        v-model="typed"
        size="small"
        autocomplete="off"
        spellcheck="false"
        @keydown.enter.prevent="resume"
      />
    </div>
    <div class="flex gap-2">
      <Button
        v-if="!item.fromResponse"
        size="small"
        :label="`Reconnect ${item.title}`"
        :disabled="!phraseMatches"
        @click="resume"
      />
      <Button
        size="small"
        severity="secondary"
        outlined
        label="Close"
        @click="emit('close')"
      />
    </div>
  </div>
</template>
