<script setup lang="ts">
import Button from "primevue/button";
import InputText from "primevue/inputtext";
import Select from "primevue/select";
import Textarea from "primevue/textarea";
import ToggleSwitch from "primevue/toggleswitch";
import { inputClass } from "@/primevue/preset";
import { ColumnEditor, type Column as ColumnSpec } from "@/types/projection";
import { useGrid } from "./gridContext";

defineProps<{ col: ColumnSpec }>();

const { editor } = useGrid();
const draft = editor.draft;
</script>

<template>
  <div class="flex w-full items-center" data-test="cell-editor">
    <Select
      v-if="col.editor === ColumnEditor.Select"
      v-model="draft"
      :options="col.options ?? []"
      option-label="label"
      option-value="value"
      class="w-full"
      :aria-label="col.label"
    />
    <div
      v-else-if="col.editor === ColumnEditor.Toggle"
      class="flex w-full items-center"
    >
      <ToggleSwitch
        :aria-label="col.label"
        :model-value="draft === true || draft === 'true'"
        @update:model-value="draft = $event"
      />
    </div>
    <InputText
      v-else-if="col.editor === ColumnEditor.Number"
      :model-value="draft == null ? '' : String(draft)"
      inputmode="decimal"
      :aria-label="col.label"
      :class="inputClass"
      :placeholder="draft === null ? 'NULL' : undefined"
      @update:model-value="draft = $event"
    />
    <Textarea
      v-else-if="col.editor === ColumnEditor.Textarea"
      :model-value="draft == null ? '' : String(draft)"
      rows="3"
      :aria-label="col.label"
      class="w-full"
      @update:model-value="draft = $event"
    />
    <InputText
      v-else
      :aria-label="col.label"
      :model-value="draft == null ? '' : String(draft)"
      :class="inputClass"
      :placeholder="draft === null ? 'NULL' : undefined"
      @update:model-value="draft = $event"
    />
    <Button
      v-if="col.nullable && draft !== null"
      type="button"
      size="small"
      text
      severity="secondary"
      label="NULL"
      title="Set NULL"
      aria-label="Set NULL"
      data-test="cell-set-null"
      class="ml-1 shrink-0"
      @mousedown.prevent
      @click="draft = null"
    />
  </div>
</template>
