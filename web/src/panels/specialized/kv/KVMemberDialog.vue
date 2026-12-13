<script setup lang="ts">
import { isNumericText } from "@/lib/exactNumber";
import { computed, ref, watch } from "vue";
import Button from "primevue/button";
import Dialog from "primevue/dialog";
import InputText from "primevue/inputtext";
import Textarea from "primevue/textarea";
import { dialogRoot } from "@/primevue/preset";
import type { KVMember, KVScore } from "./types";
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
const score = ref("0");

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
    (!hasScore.value || parseScore(score.value) !== null),
);

// Redis accepts ±inf as a score; anything else must be a finite number.
function parseScore(text: string): KVScore | null {
  const t = text.trim().toLowerCase();
  if (t === "inf" || t === "+inf") return "inf";
  if (t === "-inf") return "-inf";
  if (!isNumericText(t)) return null;
  const n = Number(t);
  return Number.isFinite(n) ? n : null;
}

watch(visible, (open) => {
  if (!open) return;
  name.value = props.member?.member ?? "";
  value.value = props.member?.value ?? "";
  score.value = String(props.member?.score ?? 0);
});

function submit(): void {
  if (!valid.value) return;
  const edit: KVMemberEdit = { member: name.value };
  if (hasValue.value) edit.value = value.value;
  if (hasScore.value) edit.score = parseScore(score.value) ?? 0;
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
        <label class="mb-1 block text-xs text-muted-color">{{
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
        <label class="mb-1 block text-xs text-muted-color">Value</label>
        <Textarea
          v-model="value"
          class="w-full font-mono text-sm"
          rows="4"
          auto-resize
          aria-label="Value"
        />
      </div>
      <div v-if="hasScore" class="w-44">
        <label class="mb-1 block text-xs text-muted-color">Score</label>
        <InputText
          v-model="score"
          class="w-full font-mono text-sm"
          inputmode="decimal"
          aria-label="Score"
          aria-describedby="kv-score-hint"
        />
        <small id="kv-score-hint" class="mt-1 block text-xs text-muted-color"
          >A number, inf or -inf</small
        >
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
