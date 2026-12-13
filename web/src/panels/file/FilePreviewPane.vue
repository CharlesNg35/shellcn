<script setup lang="ts">
import FilePane from "./FilePane.vue";
import type { useFilePreview } from "./composables/useFilePreview";
import type { FileFeedback } from "./composables/useFileFeedback";

const props = defineProps<{
  preview: ReturnType<typeof useFilePreview>;
  feedback: FileFeedback;
  closable?: boolean;
}>();
const emit = defineEmits<{ retry: []; download: []; close: [] }>();

// The preview composable owns the draft; this pane only relays edits to it.
function setEditContent(value: string): void {
  const draft = props.preview.editContent;
  draft.value = value;
}
</script>

<template>
  <FilePane
    :edit-content="props.preview.editContent.value"
    :selected="props.preview.selected.value"
    :content="props.preview.content.value"
    :can-edit="props.preview.canEdit.value"
    :stream-src="props.preview.streamSrc.value"
    :language="props.preview.language.value"
    :loading="props.preview.loading.value"
    :error="props.preview.error.value"
    :mutating="props.feedback.mutating.value"
    :saving="props.feedback.operation.value === 'save'"
    :dirty="props.preview.dirty.value"
    :download-href="props.preview.downloadHref.value"
    :closable="props.closable"
    @update:edit-content="setEditContent"
    @save="props.preview.save"
    @retry="emit('retry')"
    @download="emit('download')"
    @close="emit('close')"
  />
</template>
