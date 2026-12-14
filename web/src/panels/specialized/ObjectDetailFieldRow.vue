<script setup lang="ts">
import { rowLinks } from "@/types/projection";
import { computed } from "vue";
import Button from "primevue/button";
import ProgressBar from "primevue/progressbar";
import AppIcon from "@/components/AppIcon.vue";
import type {
  ObjectDetailField,
  ResourceIdentity,
  Row,
} from "@/types/projection";
import StatusBadge from "../shared/StatusBadge.vue";
import EmptyValue from "../shared/EmptyValue.vue";
import BoolValue from "../shared/BoolValue.vue";
import ListChips from "../shared/ListChips.vue";
import { listItems } from "../shared/listValue";
import { isEmptyValue } from "../shared/severity";
import {
  opsDetailLabel,
  opsDetailRow,
  opsDetailValue,
  opsUsageCaption,
  opsUsageRow,
} from "@/primevue/preset";
import {
  boolValue,
  formatFieldValue,
  humanize,
  isTimeField,
  isUnsetTime,
  isWideField,
  parseTime,
  relativeTime,
  usageCaption,
  usageMainText,
  usagePercent,
  usageLevelText,
  usageToneClass,
  valueFor,
} from "./objectDetailFormat";

const props = defineProps<{
  field: ObjectDetailField;
  record: Row;
  now?: Date;
  copied?: boolean;
  revealed?: string;
  revealing?: boolean;
  span?: "full" | "half";
}>();

const emit = defineEmits<{
  copy: [field: ObjectDetailField];
  reveal: [field: ObjectDetailField];
  open: [ref: ResourceIdentity];
}>();

const label = computed(() => props.field.label ?? humanize(props.field.key));
const value = computed(() => valueFor(props.record, props.field));
const text = computed(() => formatFieldValue(value.value, props.field));
const bool = computed(() => boolValue(value.value, props.field.type));
const unset = computed(
  () =>
    isEmptyValue(value.value) ||
    (isTimeField(props.field) && isUnsetTime(value.value)),
);
const time = computed(() =>
  isTimeField(props.field) && !unset.value ? parseTime(value.value) : null,
);
const link = computed(() =>
  isEmptyValue(value.value) ? null : rowLinks(props.record)?.[props.field.key],
);
const wide = computed(() =>
  props.span ? props.span === "full" : isWideField(props.field, value.value),
);
// Every plain value can be copied. The button follows the value and shows
// while its row is hovered or holds focus; touch screens always show it.
const copyReveal =
  "transition-opacity group-focus-within:opacity-100 group-hover:opacity-100 motion-reduce:transition-none [@media(hover:hover)]:opacity-0";
const copyable = computed(
  () =>
    !props.field.redacted &&
    !props.field.usage &&
    !unset.value &&
    props.field.type !== "badge" &&
    bool.value === null,
);
</script>

<template>
  <div
    data-field
    class="group border-b border-surface-100 last:border-b-0 dark:border-surface-800"
    :class="[
      field.usage ? opsUsageRow : opsDetailRow,
      { '@4xl:col-span-2': wide },
    ]"
  >
    <dt :class="[opsDetailLabel, 'col-start-1 @md:col-auto']">
      {{ label }}
    </dt>

    <dd v-if="field.usage" class="col-start-1 min-w-0 @md:col-auto">
      <div
        class="flex min-w-0 flex-col gap-2 @md:grid @md:grid-cols-[minmax(0,1fr)_minmax(0,1.5fr)] @md:items-center"
      >
        <span
          class="min-w-0 truncate font-medium text-surface-900 dark:text-surface-100"
        >
          {{ usageMainText(record, field) }}
        </span>
        <ProgressBar
          :value="usagePercent(record, field) ?? 0"
          :show-value="false"
          :aria-label="label"
          :pt="{ value: usageToneClass(record, field) }"
          class="h-2 w-full"
        />
      </div>
      <div
        v-if="usageCaption(record, field) || usageLevelText(record, field)"
        :class="opsUsageCaption"
        data-test="usage-caption"
      >
        <span>{{ usageCaption(record, field) }}</span>
        <span
          v-if="usageLevelText(record, field)"
          :class="[
            'text-right font-medium',
            usageLevelText(record, field)!.class,
          ]"
          data-test="usage-level"
          >{{ usageLevelText(record, field)!.label }}</span
        >
      </div>
    </dd>

    <dd
      v-else
      :class="[
        opsDetailValue,
        'col-start-1 flex items-start gap-1 @md:col-auto',
      ]"
    >
      <div class="min-w-0">
        <span
          v-if="field.redacted && revealed !== undefined"
          class="font-mono break-all"
          >{{ revealed }}</span
        >
        <span
          v-else-if="field.redacted"
          class="inline-flex items-center gap-2 font-mono text-muted-color"
          ><span aria-label="Hidden value">********</span>
          <Button
            v-if="field.reveal"
            type="button"
            variant="text"
            size="small"
            label="Reveal"
            :loading="revealing"
            :aria-label="`Reveal ${label}`"
            @click="emit('reveal', field)"
        /></span>
        <StatusBadge
          v-else-if="field.type === 'badge'"
          :value="value"
          :text="text"
          :severities="field.severities"
        />
        <ListChips
          v-else-if="field.type === 'list' && listItems(value)"
          :items="listItems(value)!"
        />
        <BoolValue v-else-if="bool !== null" :value="bool" />
        <Button
          v-else-if="link"
          type="button"
          variant="link"
          :aria-label="`Open ${text}`"
          class="max-w-full justify-start text-left whitespace-normal!"
          @click="emit('open', link)"
        >
          <span class="[overflow-wrap:anywhere]">{{ text }}</span>
          <AppIcon
            :icon="{ type: 'lucide', value: 'arrow-up-right' }"
            :size="12"
          />
        </Button>
        <span v-else-if="unset && field.emptyText" class="text-muted-color">{{
          field.emptyText
        }}</span>
        <EmptyValue v-else-if="unset" />
        <time
          v-else-if="time"
          :datetime="String(value)"
          :title="time.toLocaleString()"
          class="tabular-nums"
          >{{ relativeTime(time, now ?? new Date()) }}</time
        >
        <span v-else>{{ text }}</span>
      </div>
      <Button
        v-if="copyable"
        class="-my-1 shrink-0"
        :class="copied ? '' : copyReveal"
        type="button"
        text
        rounded
        severity="secondary"
        size="small"
        :aria-label="`Copy ${label}`"
        @click="emit('copy', field)"
      >
        <AppIcon
          :icon="{ type: 'lucide', value: copied ? 'check' : 'copy' }"
          :size="13"
        />
      </Button>
    </dd>
  </div>
</template>
