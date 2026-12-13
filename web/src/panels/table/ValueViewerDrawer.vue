<script setup lang="ts">
import { computed, ref, watch } from "vue";
import Drawer from "primevue/drawer";
import Button from "primevue/button";
import Tabs from "primevue/tabs";
import TabList from "primevue/tablist";
import Tab from "primevue/tab";
import TabPanels from "primevue/tabpanels";
import TabPanel from "primevue/tabpanel";
import Tree from "primevue/tree";
import type { TreeNode } from "primevue/treenode";
import { useToast } from "primevue/usetoast";
import { drawerRoot } from "@/primevue/preset";
import AppIcon from "@/components/AppIcon.vue";
import { writeClipboardText } from "../streaming/terminal/clipboardWrite";
import { structuredPreview } from "./cells/cellFormat";
import { isStructuredValue } from "./cellEditing";

const props = defineProps<{
  visible: boolean;
  title: string;
  subtitle?: string;
  value: unknown;
  // The display form of a scalar (formatted date, NULL marker, …).
  text: string;
}>();
const emit = defineEmits<{ "update:visible": [value: boolean] }>();

const toast = useToast();
const structured = computed(() => isStructuredValue(props.value));
const tab = ref("tree");
watch(
  () => props.visible,
  (open) => {
    if (open) tab.value = structured.value ? "tree" : "text";
  },
);

const rawText = computed(() => {
  const v = props.value;
  if (v === null || v === undefined) return "";
  return typeof v === "object" ? JSON.stringify(v, null, 2) : String(v);
});

const MAX_TREE_NODES = 2000;

function nodes(
  value: unknown,
  path: string,
  budget: { n: number },
): TreeNode[] {
  const entries: [string, unknown][] = Array.isArray(value)
    ? value.map((v, i) => [String(i), v])
    : Object.entries(value as Record<string, unknown>);
  const out: TreeNode[] = [];
  for (const [key, v] of entries) {
    if (budget.n-- <= 0) break;
    const id = `${path}/${key}`;
    const nested = isStructuredValue(v);
    out.push({
      key: id,
      label: key,
      data: nested ? structuredPreview(v) : scalar(v),
      leaf: !nested,
      children: nested ? nodes(v, id, budget) : undefined,
    });
  }
  return out;
}

function scalar(v: unknown): string {
  if (v === null) return "null";
  if (typeof v === "string") return JSON.stringify(v);
  return String(v);
}

const tree = computed<TreeNode[]>(() =>
  structured.value && props.visible
    ? nodes(props.value, "", { n: MAX_TREE_NODES })
    : [],
);
const expanded = ref<Record<string, boolean>>({});
watch(tree, (t) => {
  expanded.value = Object.fromEntries(
    t.filter((n) => !n.leaf).map((n) => [n.key, true]),
  );
});

async function copy(): Promise<void> {
  const ok = await writeClipboardText(rawText.value);
  toast.add({
    severity: ok ? "success" : "error",
    summary: ok ? "Copied" : "Copy failed",
    life: 2000,
  });
}
</script>

<template>
  <Drawer
    :visible="visible"
    position="right"
    :header="title"
    :pt="{
      root: drawerRoot('max-w-xl'),
      content: 'flex min-h-0 flex-1 flex-col',
    }"
    data-test="value-viewer"
    @update:visible="emit('update:visible', $event)"
  >
    <div
      class="flex items-center gap-2 border-b border-surface-200 px-4 py-2 dark:border-surface-800"
    >
      <span
        v-if="subtitle"
        class="min-w-0 flex-1 truncate text-xs text-surface-500 dark:text-surface-400"
        >{{ subtitle }}</span
      >
      <Button
        type="button"
        size="small"
        severity="secondary"
        variant="outlined"
        class="ml-auto"
        data-test="value-viewer-copy"
        @click="copy"
      >
        <AppIcon :icon="{ type: 'lucide', value: 'copy' }" :size="14" />
        Copy
      </Button>
    </div>
    <Tabs v-if="structured" v-model:value="tab" class="min-h-0 flex-1 px-4">
      <TabList>
        <Tab value="tree">Tree</Tab>
        <Tab value="text">JSON</Tab>
      </TabList>
      <TabPanels>
        <TabPanel value="tree">
          <Tree
            v-model:expanded-keys="expanded"
            :value="tree"
            class="p-0"
            :pt="{
              nodeContent:
                'mx-0 my-px flex cursor-default items-center gap-1.5 rounded-md px-1 py-1 hover:bg-surface-100 dark:hover:bg-surface-800',
            }"
          >
            <template #default="{ node }">
              <span class="font-mono text-xs">
                <span class="text-primary-700 dark:text-primary-300">{{
                  node.label
                }}</span>
                <span class="text-surface-400">: </span>
                <span class="text-surface-700 dark:text-surface-200">{{
                  node.data
                }}</span>
              </span>
            </template>
          </Tree>
        </TabPanel>
        <TabPanel value="text">
          <pre
            class="rounded-md bg-surface-50 p-3 font-mono text-xs leading-relaxed wrap-break-word whitespace-pre-wrap text-surface-800 dark:bg-surface-900 dark:text-surface-100"
            >{{ rawText }}</pre
          >
        </TabPanel>
      </TabPanels>
    </Tabs>
    <div v-else class="min-h-0 flex-1 overflow-auto p-4">
      <p
        v-if="text !== rawText"
        class="mb-2 text-xs text-surface-500 dark:text-surface-400"
      >
        {{ text }}
      </p>
      <pre
        class="font-mono text-sm leading-relaxed wrap-break-word whitespace-pre-wrap text-surface-800 dark:text-surface-100"
        data-test="value-viewer-text"
        >{{ rawText || text }}</pre
      >
    </div>
  </Drawer>
</template>
