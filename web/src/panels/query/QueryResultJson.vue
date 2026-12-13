<script setup lang="ts">
import { computed } from "vue";
import CodeTextEditor from "../shared/CodeTextEditor.vue";
import { toJSON } from "../shared/exportData";
import type { StatementResult } from "./queryResults";

const props = defineProps<{ result: StatementResult; label?: string }>();

const text = computed(() => toJSON(props.result.columns, props.result.rows));
</script>

<template>
  <div class="min-h-0 flex-1 overflow-hidden" data-test="query-result-json">
    <CodeTextEditor
      :value="text"
      language="json"
      readonly
      foldable
      :aria-label="`${label ?? 'Query'} result as JSON`"
    />
  </div>
</template>
