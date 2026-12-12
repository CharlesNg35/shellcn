<script setup lang="ts">
import { computed, ref, watch } from "vue";
import Button from "primevue/button";
import Dialog from "primevue/dialog";
import InputNumber from "primevue/inputnumber";
import InputText from "primevue/inputtext";
import Textarea from "primevue/textarea";
import { dialogRoot } from "@/primevue/preset";
import type { KVMember } from "./types";
import type { KVMemberEdit } from "./useKVMembers";

const props = defineProps<{
  type: string;
  // The member being edited; null adds a new one.
  member: KVMember | null;
  saving: boolean;
}>();
const visible = defineModel<boolean>("visible", { required: true });
const emit = defineEmits<{ save: [edit: KVMemberEdit] }>();

const name = ref("");
const value = ref("");
const score = ref<number | null>(0);

const isList = computed(() => props.type === "list");
const hasValue = computed(() => props.type === "hash");
const hasScore = computed(() => props.type === "zset");
const nameLabel = computed(() =>
  props.type === "hash" ? "Field" : isList.value ? "Value" : "Member",
);
const header = computed(() => {
  if (!props.member) return isList.value ? "Append item" : "Add member";
  return isList.value ? `Edit item ${props.member.index}` : "Edit member";
});
const valid = computed(
  () =>
    (isList.value || name.value !== "") &&
    (!hasScore.value || Number.isFinite(score.value)),
);

watch(visible, (open) => {
  if (!open) return;
  name.value = props.member?.member ?? "";
  value.value = props.member?.value ?? "";
  score.value = props.member?.score ?? 0;
});

function submit(): void {
  if (!valid.value) return;
  const edit: KVMemberEdit = { member: name.value };
  if (hasValue.value) edit.value = value.value;
  if (hasScore.value) edit.score = score.value ?? 0;
  emit("save", edit);
}
</script>

<template>
  <Dialog
    v-model:visible="visible"
    modal
    :header="header"
    :pt="{ root: dialogRoot('max-w-lg') }"
  >
    <form class="flex flex-col gap-4" @submit.prevent="submit">
      <div>
        <label class="mb-1 block text-xs text-surface-400">{{
          nameLabel
        }}</label>
        <Textarea
          v-if="isList"
          v-model="name"
          class="w-full font-mono text-sm"
          rows="4"
          auto-resize
          :aria-label="nameLabel"
        />
        <InputText
          v-else
          v-model="name"
          class="w-full font-mono text-sm"
          :aria-label="nameLabel"
          autofocus
        />
      </div>
      <div v-if="hasValue">
        <label class="mb-1 block text-xs text-surface-400">Value</label>
        <Textarea
          v-model="value"
          class="w-full font-mono text-sm"
          rows="4"
          auto-resize
          aria-label="Value"
        />
      </div>
      <div v-if="hasScore" class="w-44">
        <label class="mb-1 block text-xs text-surface-400">Score</label>
        <InputNumber
          v-model="score"
          :max-fraction-digits="10"
          :use-grouping="false"
          aria-label="Score"
        />
      </div>
    </form>
    <template #footer>
      <Button
        type="button"
        severity="secondary"
        outlined
        label="Cancel"
        @click="visible = false"
      />
      <Button
        type="button"
        label="Save"
        aria-label="Save member"
        :loading="saving"
        :disabled="saving || !valid"
        @click="submit"
      />
    </template>
  </Dialog>
</template>
