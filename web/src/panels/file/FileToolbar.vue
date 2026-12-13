<script setup lang="ts">
import { computed, ref } from "vue";
import Button from "primevue/button";
import FileUpload from "primevue/fileupload";
import type { FileUploadUploaderEvent } from "primevue/fileupload";
import IconField from "primevue/iconfield";
import InputIcon from "primevue/inputicon";
import InputText from "primevue/inputtext";
import Menu from "primevue/menu";
import type { MenuItem } from "primevue/menuitem";
import Select from "primevue/select";
import SelectButton from "primevue/selectbutton";
import AppIcon from "@/components/AppIcon.vue";
import type { FileSortKey } from "./fileTypes";
import {
  searchFieldClass,
  searchIconLeftClass,
  searchInputClass,
  smallSecondaryButtonClass,
} from "@/primevue/preset";
import { cn } from "@/utils/cn";

const filter = defineModel<string>("filter", { default: "" });
const sortKey = defineModel<FileSortKey>("sortKey", { default: "name" });
const sortDir = defineModel<"asc" | "desc">("sortDir", { default: "asc" });
const showHidden = defineModel<boolean>("showHidden", { default: false });

const props = withDefaults(
  defineProps<{
    viewMode: "split" | "grid";
    canUpload: boolean;
    canUploadFolder?: boolean;
    canMkdir: boolean;
    canRename: boolean;
    canDelete: boolean;
    canShowRename: boolean;
    canShowDelete: boolean;
    canDownload?: boolean;
    canSearch?: boolean;
    multipleUpload: boolean;
    uploadTitle?: string;
    uploadFieldName: string;
    mutating: boolean;
    loading: boolean;
    statusLabel?: string;
    hiddenCount?: number;
    blockedReason?: string;
  }>(),
  {
    canUploadFolder: false,
    canDownload: false,
    canSearch: false,
    uploadTitle: "Upload files",
    statusLabel: "",
    hiddenCount: 0,
    blockedReason: "",
  },
);

const emit = defineEmits<{
  "update:viewMode": [mode: "split" | "grid"];
  upload: [event: FileUploadUploaderEvent];
  "upload-folder": [];
  mkdir: [];
  rename: [];
  delete: [];
  download: [];
  refresh: [];
  search: [term: string];
}>();

const sortOptions = [
  { label: "Name", value: "name" },
  { label: "Size", value: "size" },
  { label: "Modified", value: "modified" },
];

const searchClass = cn(searchInputClass, "h-7 py-1 pl-8 pr-7 text-xs");

function toggleSortDir(): void {
  sortDir.value = sortDir.value === "asc" ? "desc" : "asc";
}

const hiddenLabel = computed(() =>
  showHidden.value ? "Hide hidden files" : "Show hidden files",
);

// Narrow panels fold sorting, hidden files and refresh into one menu instead
// of wrapping the toolbar onto a second row.
const moreMenu = ref<InstanceType<typeof Menu> | null>(null);
const moreItems = computed<MenuItem[]>(() => [
  {
    label: "Sort by",
    items: sortOptions.map((o) => ({
      label: o.label,
      icon: sortKey.value === o.value ? "check" : "",
      command: () => (sortKey.value = o.value as FileSortKey),
    })),
  },
  {
    label: "Order",
    items: [
      {
        label: "Ascending",
        icon: sortDir.value === "asc" ? "check" : "",
        command: () => (sortDir.value = "asc"),
      },
      {
        label: "Descending",
        icon: sortDir.value === "desc" ? "check" : "",
        command: () => (sortDir.value = "desc"),
      },
    ],
  },
  { separator: true },
  {
    label: "Show hidden files",
    icon: showHidden.value ? "check" : "",
    command: () => (showHidden.value = !showHidden.value),
  },
  {
    label: "Refresh",
    icon: "refresh-cw",
    disabled: props.loading || props.mutating,
    command: () => emit("refresh"),
  },
]);

const mode = computed({
  get: () => props.viewMode,
  set: (value) => emit("update:viewMode", value as "split" | "grid"),
});

const viewOptions = [
  { label: "Split view", value: "split", icon: "panel-left" },
  { label: "Grid view", value: "grid", icon: "layout-grid" },
];

// The selected-item action group (and its divider) only appears when at least
// one of those actions is available for the current selection.
const hasContextActions = computed(
  () => props.canShowRename || props.canShowDelete || props.canDownload,
);

function onFilterEnter(): void {
  if (props.canSearch && filter.value.trim()) emit("search", filter.value);
}
</script>

<template>
  <div
    class="@container shrink-0 border-b border-surface-200 px-3 py-2 dark:border-surface-800"
  >
    <div class="flex min-h-8 flex-wrap items-center gap-2">
      <FileUpload
        v-if="canUpload"
        mode="basic"
        :pt="{ pcChooseButton: { root: smallSecondaryButtonClass } }"
        :name="uploadFieldName"
        :multiple="multipleUpload"
        custom-upload
        auto
        choose-label="Upload"
        :title="uploadTitle"
        @uploader="emit('upload', $event)"
      >
        <template #chooseicon>
          <AppIcon :icon="{ type: 'lucide', value: 'upload' }" :size="14" />
        </template>
      </FileUpload>
      <Button
        v-if="canUploadFolder"
        type="button"
        severity="secondary"
        size="small"
        title="Upload a folder with everything inside it"
        aria-label="Upload folder"
        @click="emit('upload-folder')"
      >
        <template #icon>
          <AppIcon :icon="{ type: 'lucide', value: 'folder-up' }" :size="15" />
        </template>
      </Button>
      <Button
        v-if="canMkdir"
        type="button"
        severity="secondary"
        size="small"
        label="New folder"
        :disabled="mutating"
        title="Create folder"
        @click="emit('mkdir')"
      >
        <template #icon>
          <AppIcon
            :icon="{ type: 'lucide', value: 'folder-plus' }"
            :size="15"
          />
        </template>
      </Button>
      <span
        v-if="blockedReason"
        class="inline-flex min-w-0 items-center gap-1 text-xs text-surface-500 dark:text-surface-400"
        role="note"
        :title="blockedReason"
      >
        <AppIcon
          :icon="{ type: 'lucide', value: 'lock' }"
          :size="13"
          class="shrink-0"
        />
        <span class="truncate @max-xl:sr-only">Read-only</span>
      </span>

      <span
        v-if="hasContextActions"
        class="mx-0.5 h-5 w-px bg-surface-200 dark:bg-surface-800"
        aria-hidden="true"
      />
      <Button
        v-if="canShowRename"
        type="button"
        severity="secondary"
        size="small"
        :disabled="!canRename || mutating"
        title="Rename selected item"
        aria-label="Rename selected item"
        @click="emit('rename')"
      >
        <template #icon>
          <AppIcon :icon="{ type: 'lucide', value: 'pencil' }" :size="15" />
        </template>
      </Button>
      <Button
        v-if="canDownload"
        type="button"
        severity="secondary"
        size="small"
        title="Download selected file"
        aria-label="Download selected file"
        @click="emit('download')"
      >
        <template #icon>
          <AppIcon :icon="{ type: 'lucide', value: 'download' }" :size="15" />
        </template>
      </Button>
      <Button
        v-if="canShowDelete"
        type="button"
        severity="danger"
        outlined
        size="small"
        :disabled="!canDelete || mutating"
        title="Delete selected item"
        aria-label="Delete selected item"
        @click="emit('delete')"
      >
        <template #icon>
          <AppIcon :icon="{ type: 'lucide', value: 'trash-2' }" :size="15" />
        </template>
      </Button>

      <div class="ml-auto flex flex-wrap items-center gap-2">
        <IconField :class="[searchFieldClass, 'w-44 @sm:w-56']">
          <InputIcon :class="[searchIconLeftClass, 'left-2.5']">
            <AppIcon :icon="{ type: 'lucide', value: 'search' }" :size="14" />
          </InputIcon>
          <InputText
            v-model="filter"
            type="search"
            :placeholder="
              canSearch ? 'Filter, Enter for subfolders…' : 'Filter files…'
            "
            aria-label="Filter files"
            :aria-keyshortcuts="canSearch ? 'Enter' : undefined"
            :class="searchClass"
            @keydown.enter.prevent="onFilterEnter"
          />
          <Button
            v-if="filter"
            type="button"
            aria-label="Clear filter"
            title="Clear filter"
            text
            rounded
            severity="secondary"
            size="small"
            :pt="{
              root: 'absolute top-1/2 right-1.5 h-7 w-7 -translate-y-1/2 p-0 text-surface-400',
            }"
            @click="filter = ''"
          >
            <AppIcon :icon="{ type: 'lucide', value: 'x' }" :size="14" />
          </Button>
        </IconField>
        <Button
          v-if="canSearch"
          type="button"
          severity="secondary"
          size="small"
          :disabled="!filter.trim()"
          title="Search this folder and its subfolders"
          aria-label="Search subfolders"
          @click="emit('search', filter)"
        >
          <template #icon>
            <AppIcon
              :icon="{ type: 'lucide', value: 'folder-search' }"
              :size="15"
            />
          </template>
        </Button>

        <div
          v-if="viewMode === 'grid'"
          class="flex items-center gap-1 @max-3xl:hidden"
        >
          <div class="w-32 @sm:w-40">
            <Select
              v-model="sortKey"
              size="small"
              :options="sortOptions"
              option-label="label"
              option-value="value"
              aria-label="Sort files by"
            />
          </div>
          <Button
            type="button"
            severity="secondary"
            size="small"
            :title="sortDir === 'asc' ? 'Ascending' : 'Descending'"
            :aria-label="`Sort direction: ${sortDir === 'asc' ? 'ascending' : 'descending'}`"
            @click="toggleSortDir"
          >
            <template #icon>
              <AppIcon
                :icon="{
                  type: 'lucide',
                  value: sortDir === 'asc' ? 'arrow-up' : 'arrow-down',
                }"
                :size="15"
              />
            </template>
          </Button>
        </div>

        <Button
          type="button"
          severity="secondary"
          size="small"
          class="@max-3xl:hidden"
          :title="
            hiddenCount && !showHidden
              ? `${hiddenLabel} (${hiddenCount} here)`
              : hiddenLabel
          "
          :aria-label="hiddenLabel"
          :aria-pressed="showHidden"
          @click="showHidden = !showHidden"
        >
          <template #icon>
            <AppIcon
              :icon="{ type: 'lucide', value: showHidden ? 'eye' : 'eye-off' }"
              :size="15"
            />
          </template>
        </Button>

        <Button
          type="button"
          severity="secondary"
          size="small"
          class="@max-3xl:hidden"
          title="Refresh folder"
          aria-label="Refresh folder"
          :disabled="loading || mutating"
          @click="emit('refresh')"
        >
          <template #icon>
            <AppIcon
              :icon="{ type: 'lucide', value: 'refresh-cw' }"
              :size="15"
              :loading="loading"
            />
          </template>
        </Button>

        <Button
          type="button"
          severity="secondary"
          size="small"
          class="@3xl:hidden"
          title="Sort, hidden files and refresh"
          aria-label="More file actions"
          aria-haspopup="true"
          @click="moreMenu?.toggle($event)"
        >
          <template #icon>
            <AppIcon :icon="{ type: 'lucide', value: 'ellipsis' }" :size="15" />
          </template>
        </Button>
        <Menu ref="moreMenu" :model="moreItems" popup>
          <template #itemicon="{ item }">
            <AppIcon
              v-if="item.icon"
              :icon="{ type: 'lucide', value: item.icon as string }"
              :size="14"
              class="mr-2 shrink-0"
            />
            <span
              v-else
              class="mr-2 inline-block w-3.5 shrink-0"
              aria-hidden="true"
            />
          </template>
        </Menu>

        <SelectButton
          v-model="mode"
          :options="viewOptions"
          option-label="label"
          option-value="value"
          :allow-empty="false"
          aria-label="File browser view"
        >
          <template #option="{ option }">
            <AppIcon
              :icon="{ type: 'lucide', value: option.icon }"
              :size="14"
              :title="option.label"
            />
            <span class="sr-only">{{ option.label }}</span>
          </template>
        </SelectButton>
      </div>
    </div>

    <p
      v-if="statusLabel"
      class="mt-2 truncate text-xs text-surface-500 dark:text-surface-400"
      role="status"
      aria-live="polite"
    >
      {{ statusLabel }}
    </p>
  </div>
</template>
