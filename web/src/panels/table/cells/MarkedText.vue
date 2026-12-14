<script setup lang="ts">
import { computed } from "vue";
import { markRanges, type TextMatcher } from "@/lib/textMatch";
import { matchMark } from "@/primevue/preset";

// Text with what a matcher finds in it marked; plain text when there is none.
const props = defineProps<{ text: string; matcher: TextMatcher | null }>();

const parts = computed(() =>
  props.matcher
    ? markRanges([{ text: props.text }], props.matcher(props.text))
    : null,
);
</script>

<template>
  <template v-if="parts"
    ><template v-for="(p, i) in parts" :key="i"
      ><mark v-if="p.match" :class="matchMark" data-cell-match>{{
        p.text
      }}</mark
      ><template v-else>{{ p.text }}</template></template
    ></template
  ><template v-else>{{ text }}</template>
</template>
