<script setup lang="ts">
import { ref, watch } from "vue";
import Button from "primevue/button";
import Checkbox from "primevue/checkbox";
import AppIcon from "@/components/AppIcon.vue";
import { highlight } from "@/lib/textMatch";
import { checkbox, gridClasses, matchMark } from "@/primevue/preset";
import {
  ColumnType,
  type Column as ColumnSpec,
  type Row,
} from "@/types/projection";
import StatusBadge from "../../shared/StatusBadge.vue";
import BoolValue from "../../shared/BoolValue.vue";
import ListChips from "../../shared/ListChips.vue";
import { listItems } from "../../shared/listValue";
import { boolValue } from "../../specialized/objectDetailFormat";
import GridCellEditor from "./GridCellEditor.vue";
import RowInlineActions from "../RowInlineActions.vue";
import TreeToggle from "../tree/TreeToggle.vue";
import { treeCellPadding } from "../tree/treeIndent";
import { useGrid } from "./gridContext";

// Props are plain values on purpose: a row whose props are unchanged is not
// re-rendered when the virtual window moves or a sibling row changes.
const props = defineProps<{
  row: Row;
  rid: string;
  // aria-rowindex: the row's place in the whole result; the header row is 1.
  position: number;
  columns: ColumnSpec[];
  selected: boolean;
  menuOpen: boolean;
  editingKey: string | null;
  height?: number;
  // Set while the list scrolls: a row mounting then skips its action buttons
  // and links until scrolling pauses. Rows already on screen keep theirs.
  lite?: boolean;
  // Tree rows: the row's depth (1 for roots) and place among its siblings.
  level?: number;
  setSize?: number;
  posInSet?: number;
  expandable?: boolean;
  expanded?: boolean;
  treeLoading?: boolean;
  // Set on the pseudo row that loads the next page of this parent's children.
  moreOf?: string;
}>();

const bare = ref(Boolean(props.lite));
watch(
  () => props.lite,
  (lite) => {
    if (!lite) bare.value = false;
  },
);

const g = useGrid();

// The cell's text split at what the search or a column filter matched.
function marked(col: ColumnSpec) {
  return highlight([{ text: g.fitText(props.row, col) }], g.matchFor(col.key));
}

const ROW_ICON_BUTTON =
  "inline-flex h-5 w-5 items-center justify-center rounded text-surface-500 outline-none transition-colors hover:bg-surface-200 hover:text-surface-900 focus-visible:ring-2 focus-visible:ring-primary-500/50 dark:text-surface-400 dark:hover:bg-surface-700 dark:hover:text-surface-50";
const ROW_ICON_PT = { root: ROW_ICON_BUTTON };
const LINK_PT = {
  root: "inline-flex min-w-0 max-w-full items-center gap-1 p-0 text-primary-600 hover:underline dark:text-primary-400",
};
const JSON_PT = {
  root: "absolute top-1/2 right-0 -translate-y-1/2 bg-surface-0 p-0.5 opacity-0 transition-opacity group-hover/cell:opacity-100 focus:opacity-100 dark:bg-surface-900",
};
const CELL = gridClasses.bodyCell;
</script>

<template>
  <tr
    role="row"
    :data-rid="rid"
    :aria-rowindex="position"
    :aria-level="level"
    :aria-setsize="level && !moreOf ? setSize : undefined"
    :aria-posinset="level && !moreOf ? posInSet : undefined"
    :aria-expanded="expandable ? Boolean(expanded) : undefined"
    :data-tree-more="moreOf"
    :data-p-selected="selected || undefined"
    :aria-selected="g.selectable.value ? selected : undefined"
    :data-menu-open="menuOpen || undefined"
    :class="[
      gridClasses.bodyRow,
      g.rowClass(row),
      menuOpen ? 'bg-surface-100 dark:bg-surface-800' : '',
    ]"
    :style="height ? { height: `${height}px` } : undefined"
  >
    <td
      v-if="g.selectable.value"
      v-bind="g.selectBinding.value.cell"
      :class="CELL"
      :style="g.selectBinding.value.style"
      data-selection-cell
    >
      <!-- A row mounting mid-scroll draws the box alone; the real checkbox,
           the costliest part of a row to mount, follows when scrolling pauses. -->
      <span v-if="bare && !moreOf" aria-hidden="true" :class="checkbox.root">
        <span
          :class="checkbox.box"
          :data-p="selected ? 'checked' : undefined"
        />
      </span>
      <Checkbox
        v-else-if="!moreOf"
        binary
        :tabindex="-1"
        :model-value="selected"
        aria-label="Select row"
        @update:model-value="g.toggleInSelection(row)"
      />
    </td>
    <td
      v-for="(col, ci) in columns"
      :key="col.key"
      v-bind="g.columnBinding(col.key).cell"
      :class="[CELL, level && ci === 0 && 'relative']"
      :style="[
        g.columnBinding(col.key).style,
        level && ci === 0 ? { paddingLeft: treeCellPadding(level) } : {},
      ]"
      :data-editing="editingKey === col.key || undefined"
      @keydown="editingKey === col.key && g.editor.onKeydown($event)"
    >
      <template v-if="moreOf">
        <Button
          v-if="ci === 0"
          type="button"
          size="small"
          link
          tabindex="-1"
          data-test="tree-load-more"
          :label="treeLoading ? 'Loading…' : 'Load more…'"
          :disabled="treeLoading"
          :pt="LINK_PT"
          @click.stop="g.loadMoreTree(moreOf)"
        />
      </template>
      <GridCellEditor v-else-if="editingKey === col.key" :col="col" />
      <span v-else data-test="table-cell-value" :class="g.cellClass(row, col)">
        <TreeToggle
          v-if="level && ci === 0"
          :level="level"
          :expandable="Boolean(expandable)"
          :expanded="Boolean(expanded)"
          :loading="Boolean(treeLoading)"
          @toggle="g.toggleTree(row)"
        />
        <Button
          v-if="!bare && g.linkRef(row, col)"
          type="button"
          size="small"
          text
          severity="secondary"
          tabindex="-1"
          :pt="LINK_PT"
          @click.stop="g.openLink(g.linkRef(row, col)!)"
        >
          <span class="truncate" data-cell-text
            ><template v-if="g.matchFor(col.key)"
              ><template v-for="(p, i) in marked(col)" :key="i"
                ><mark v-if="p.match" :class="matchMark" data-cell-match>{{
                  p.text
                }}</mark
                ><template v-else>{{ p.text }}</template></template
              ></template
            ><template v-else>{{ g.fitText(row, col) }}</template></span
          >
          <AppIcon
            :icon="{ type: 'lucide', value: 'arrow-up-right' }"
            :size="12"
          />
        </Button>
        <StatusBadge
          v-else-if="col.type === ColumnType.Badge"
          :value="row[col.key]"
          :text="g.display(row, col)"
          :severities="col.severities"
        />
        <ListChips
          v-else-if="col.type === ColumnType.List && listItems(row[col.key])"
          :items="listItems(row[col.key])!"
          :max="3"
        />
        <BoolValue
          v-else-if="boolValue(row[col.key], col.type) !== null"
          :value="boolValue(row[col.key], col.type)!"
          :words="['true', 'false']"
          compact
        />
        <AppIcon
          v-else-if="col.type === ColumnType.Icon && g.iconCell(row, col)"
          :icon="g.iconCell(row, col)!"
          :size="16"
        />
        <template v-else-if="g.reveal.canReveal(row, col)">
          <span
            class="min-w-0 truncate font-mono"
            data-cell-text
            :aria-label="
              g.reveal.revealedValue(row, col) === undefined
                ? 'Hidden value'
                : undefined
            "
            >{{ g.reveal.revealedValue(row, col) ?? g.fitText(row, col) }}</span
          >
          <Button
            v-if="!bare"
            type="button"
            size="small"
            text
            rounded
            severity="secondary"
            :loading="g.reveal.revealing(row, col)"
            :title="
              g.reveal.revealedValue(row, col) === undefined ? 'Reveal' : 'Hide'
            "
            :aria-label="`${g.reveal.revealedValue(row, col) === undefined ? 'Reveal' : 'Hide'} ${col.label || col.key}`"
            :aria-pressed="g.reveal.revealedValue(row, col) !== undefined"
            data-test="cell-reveal"
            :pt="ROW_ICON_PT"
            @click.stop="g.reveal.toggle(row, col)"
          >
            <AppIcon
              :icon="{
                type: 'lucide',
                value:
                  g.reveal.revealedValue(row, col) === undefined
                    ? 'eye'
                    : 'eye-off',
              }"
              :size="13"
            />
          </Button>
        </template>
        <span v-else class="min-w-0 truncate" data-cell-text
          ><template v-if="g.matchFor(col.key)"
            ><template v-for="(p, i) in marked(col)" :key="i"
              ><mark v-if="p.match" :class="matchMark" data-cell-match>{{
                p.text
              }}</mark
              ><template v-else>{{ p.text }}</template></template
            ></template
          ><template v-else>{{ g.fitText(row, col) }}</template></span
        >
        <Button
          v-if="!bare && g.canJsonEditCell(col) && !g.linkRef(row, col)"
          type="button"
          size="small"
          text
          rounded
          severity="secondary"
          title="Edit JSON"
          aria-label="Edit JSON"
          tabindex="-1"
          :pt="JSON_PT"
          @click.stop="g.openJsonEdit(row, col)"
        >
          <AppIcon :icon="{ type: 'lucide', value: 'pencil' }" :size="13" />
        </Button>
      </span>
    </td>
    <td
      v-if="g.showDelete.value"
      v-bind="g.deleteBinding.value.cell"
      :class="CELL"
      :style="g.deleteBinding.value.style"
    >
      <Button
        v-if="!bare && !moreOf && g.canDelete(row)"
        type="button"
        size="small"
        text
        rounded
        :severity="g.staged.value && g.isDeleted(row) ? 'secondary' : 'danger'"
        :title="
          g.staged.value && g.isDeleted(row) ? 'Undo delete' : 'Delete row'
        "
        :aria-label="
          g.staged.value && g.isDeleted(row) ? 'Undo delete' : 'Delete row'
        "
        :pt="ROW_ICON_PT"
        tabindex="-1"
        @click.stop="g.onDeleteClick(row)"
      >
        <AppIcon
          :icon="{
            type: 'lucide',
            value:
              g.staged.value && g.isDeleted(row) ? 'rotate-ccw' : 'trash-2',
          }"
          :size="14"
          :class="g.staged.value && g.isDeleted(row) ? '' : 'text-red-500'"
        />
      </Button>
    </td>
    <td
      v-if="g.showDetail.value"
      v-bind="g.detailBinding.value.cell"
      :class="CELL"
      :style="g.detailBinding.value.style"
    >
      <Button
        v-if="!bare && !moreOf"
        type="button"
        size="small"
        text
        rounded
        severity="secondary"
        title="View details"
        aria-label="View details"
        :pt="ROW_ICON_PT"
        tabindex="-1"
        @click.stop="g.openDetail(row)"
      >
        <AppIcon
          :icon="{ type: 'lucide', value: 'panel-right-open' }"
          :size="15"
        />
      </Button>
    </td>
    <td
      v-if="g.showMenu.value && g.inlineActions.value.length"
      v-bind="g.inlineBinding.value.cell"
      :class="CELL"
      :style="g.inlineBinding.value.style"
    >
      <RowInlineActions
        v-if="!bare"
        :actions="g.inlineActions.value"
        :row="row"
        :busy-id="g.inlineBusy(row)"
        @run="(a) => g.runInline(a, row)"
      />
    </td>
    <td
      v-if="g.showMenu.value"
      v-bind="g.menuBinding.value.cell"
      :class="CELL"
      :style="g.menuBinding.value.style"
    >
      <Button
        v-if="!bare && !moreOf"
        type="button"
        size="small"
        text
        rounded
        severity="secondary"
        aria-haspopup="menu"
        aria-label="Row actions"
        title="Row actions"
        data-test="row-menu-button"
        :pt="ROW_ICON_PT"
        tabindex="-1"
        @click.stop="g.onRowMenuButton($event, row)"
      >
        <AppIcon
          :icon="{ type: 'lucide', value: 'ellipsis-vertical' }"
          :size="15"
        />
      </Button>
    </td>
  </tr>
</template>
