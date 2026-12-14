<script setup lang="ts">
import { computed, onUnmounted, reactive, ref, watch } from "vue";
import Select from "primevue/select";
import MultiSelect from "primevue/multiselect";
import AutoComplete from "primevue/autocomplete";
import InputText from "primevue/inputtext";
import ToggleSwitch from "primevue/toggleswitch";
import { fetchPage, watch as watchResource } from "@/api/dataSource";
import { SCOPE_SEPARATOR, useScopeStore } from "@/stores/scope";
import type {
  FilterOption,
  Page,
  ResourceEvent,
  Row,
  ScopeFilter,
} from "@/types/projection";
import { EventType, ScopeControl } from "@/types/projection";
import AppIcon from "@/components/AppIcon.vue";

const props = defineProps<{
  connectionId: string;
  scope: ScopeFilter[];
}>();

// Scope pickers sit in front of the largest collections a plugin exposes, so the
// bar asks for one page; once truncated the control switches to server-side
// search instead of pretending the list is complete.
const MAX_OPTIONS = 500;
const SEARCH_DEBOUNCE_MS = 250;
const VIRTUAL_THRESHOLD = 100;
const OPTION_HEIGHT = 32;
// A server search may match on the value field, so the local filter has to look
// there too or it drops the rows the server just returned.
const OPTION_FILTER_FIELDS = ["label", "value"];

const store = useScopeStore();
const options = reactive<Record<string, FilterOption[]>>({});
const suggestions = reactive<Record<string, FilterOption[]>>({});
const truncated = reactive<Record<string, boolean>>({});
const loading = ref(false);
const searchHandles = new Map<string, ReturnType<typeof setTimeout>>();
const scopeControlOverlayStyle = {
  width: "13rem",
  maxWidth: "calc(100vw - 2rem)",
};
const stops = new Map<string, () => void>();
let loadVersion = 0;

function loaded(f: ScopeFilter): FilterOption[] {
  return options[f.param] ?? [];
}

// The clear-to-default choice exists only when the manifest labels it.
function choices(f: ScopeFilter): FilterOption[] {
  return f.allLabel
    ? [{ value: "", label: f.allLabel }, ...loaded(f)]
    : loaded(f);
}

function value(f: ScopeFilter): string {
  return store.params(props.connectionId)[f.param] ?? "";
}

function set(f: ScopeFilter, v: string): void {
  store.set(props.connectionId, f.param, v);
}

function multiple(f: ScopeFilter): boolean {
  return f.multiple === true;
}

function showSearch(f: ScopeFilter): boolean {
  return f.disableSearch !== true;
}

function ensureDefault(f: ScopeFilter): void {
  if (!f.defaultValue || value(f)) return;
  if (choices(f).some((option) => option.value === f.defaultValue)) {
    set(f, f.defaultValue);
  }
}

// Members ride in one param string, joined by the shared scope separator.
function members(f: ScopeFilter): string[] {
  const v = value(f);
  return v ? v.split(SCOPE_SEPARATOR).filter(Boolean) : [];
}

function setMembers(f: ScopeFilter, vs: string[]): void {
  set(f, [...new Set(vs)].join(SCOPE_SEPARATOR));
}

// Toggle on = the first option's value; off clears the scope.
function onValue(f: ScopeFilter): string {
  return f.options?.[0]?.value ?? loaded(f)[0]?.value ?? "";
}

function optionFromRow(f: ScopeFilter, row: unknown): FilterOption | null {
  if (!f.valueField || !row || typeof row !== "object") return null;
  const record = row as Record<string, unknown>;
  const value = String(record[f.valueField] ?? "");
  if (!value) return null;
  const labelField = f.labelField ?? f.valueField;
  return {
    value,
    label: String(record[labelField] ?? record[f.valueField] ?? value),
  };
}

function setOptions(f: ScopeFilter, rows: Row[]): void {
  options[f.param] = rows
    .map((row) => optionFromRow(f, row))
    .filter((option): option is FilterOption => Boolean(option));
  suggestions[f.param] = choicesForControl(f);
  dropUnlisted(f);
  ensureDefault(f);
}

function hasChoice(f: ScopeFilter): boolean {
  return !f.hideWithoutChoice || choices(f).length > 1;
}

const shownScope = computed(() => props.scope.filter(hasChoice));

// A remembered value the complete option list no longer offers (a removed
// context, say) must not keep scoping every request.
function dropUnlisted(f: ScopeFilter): void {
  if (!f.hideWithoutChoice || multiple(f) || truncated[f.param]) return;
  const v = value(f);
  if (v && !loaded(f).some((option) => option.value === v)) set(f, "");
}

function fetchOptionPage(f: ScopeFilter, query = ""): Promise<Page<Row>> {
  return fetchPage<Row>(
    props.connectionId,
    f.optionsSource!,
    {},
    { limit: MAX_OPTIONS, filter: query ? { q: query } : undefined },
  );
}

// One round trip per sourced filter, all in flight together, so the bar renders
// after a single wait instead of N sequential ones.
async function loadOptions(filters = props.scope): Promise<void> {
  const version = ++loadVersion;
  loading.value = true;
  try {
    const sourced: ScopeFilter[] = [];
    for (const f of filters) {
      if (f.options) {
        options[f.param] = f.options;
        suggestions[f.param] = choicesForControl(f);
        ensureDefault(f);
        continue;
      }
      if (!f.optionsSource || !f.valueField) continue;
      sourced.push(f);
    }
    if (!sourced.length) return;
    const pages = await Promise.allSettled(
      sourced.map((f) => fetchOptionPage(f)),
    );
    if (version !== loadVersion) return;
    sourced.forEach((f, index) => {
      const result = pages[index]!;
      if (result.status !== "fulfilled") return;
      truncated[f.param] = Boolean(result.value.nextCursor);
      setOptions(f, result.value.items);
    });
  } finally {
    if (version === loadVersion) loading.value = false;
  }
}

// Only a truncated option set needs the server; everything else is already
// loaded and PrimeVue's own filter handles it without a round trip.
function searchOptions(f: ScopeFilter, query: string): void {
  if (!truncated[f.param] || !f.optionsSource || !f.valueField) return;
  const pending = searchHandles.get(f.param);
  if (pending) clearTimeout(pending);
  searchHandles.set(
    f.param,
    setTimeout(() => {
      const version = loadVersion;
      void fetchOptionPage(f, query.trim())
        .then((page) => {
          if (version !== loadVersion) return;
          const selected = new Set(multiple(f) ? members(f) : [value(f)]);
          const kept = loaded(f).filter(
            (option) => option.value && selected.has(option.value),
          );
          setOptions(f, page.items);
          const present = new Set(loaded(f).map((option) => option.value));
          const missing = kept.filter((option) => !present.has(option.value));
          if (!missing.length) return;
          options[f.param] = [...missing, ...loaded(f)];
          suggestions[f.param] = choicesForControl(f);
        })
        .catch(() => undefined);
    }, SEARCH_DEBOUNCE_MS),
  );
}

function optionScroller(f: ScopeFilter): { itemSize: number } | undefined {
  return loaded(f).length > VIRTUAL_THRESHOLD
    ? { itemSize: OPTION_HEIGHT }
    : undefined;
}

function applyOptionEvent(f: ScopeFilter, ev: ResourceEvent): boolean {
  const value =
    optionFromRow(f, ev.resource)?.value ??
    (ev.ref.name ? String(ev.ref.name) : "");
  if (!value) return false;
  const current = loaded(f);
  const index = current.findIndex((option) => option.value === value);
  const type = String(ev.type).toLowerCase();
  if (type === EventType.Deleted) {
    if (index === -1) return true;
    options[f.param] = current.filter((_, i) => i !== index);
    if (multiple(f)) {
      const next = members(f).filter((member) => member !== value);
      if (next.length !== members(f).length) setMembers(f, next);
    } else if (value === valueForFilter(f)) {
      set(f, "");
    }
    return true;
  }
  const option = optionFromRow(f, ev.resource);
  if (!option) return false;
  if (index === -1) options[f.param] = [...current, option];
  else
    options[f.param] = current.map((existing, i) =>
      i === index ? option : existing,
    );
  ensureDefault(f);
  return true;
}

function choicesForControl(f: ScopeFilter): FilterOption[] {
  return multiple(f) ? loaded(f) : choices(f);
}

function selectedOption(f: ScopeFilter): FilterOption | null {
  const v = value(f);
  if (!v) return null;
  return (
    choicesForControl(f).find((option) => option.value === v) ??
    (f.allowCustom ? { value: v, label: v } : null)
  );
}

function selectedOptions(f: ScopeFilter): FilterOption[] {
  return members(f)
    .map(
      (member) =>
        loaded(f).find((option) => option.value === member) ??
        (f.allowCustom ? { value: member, label: member } : null),
    )
    .filter((option): option is FilterOption => Boolean(option));
}

function optionValue(f: ScopeFilter, raw: unknown): string | null {
  if (raw == null) return "";
  if (typeof raw === "string") return f.allowCustom ? raw.trim() : null;
  if (typeof raw !== "object") return null;
  const value = (raw as Partial<FilterOption>).value;
  return typeof value === "string" ? value : null;
}

function autoCompleteValue(
  f: ScopeFilter,
): FilterOption | FilterOption[] | null {
  return multiple(f) ? selectedOptions(f) : selectedOption(f);
}

function setAutoCompleteValue(f: ScopeFilter, raw: unknown): void {
  if (multiple(f)) {
    if (!Array.isArray(raw)) return;
    const next = raw
      .map((item) => optionValue(f, item))
      .filter((item): item is string => item !== null && item !== "");
    setMembers(f, next);
    return;
  }
  const next = optionValue(f, raw);
  if (next !== null) set(f, next);
}

function complete(f: ScopeFilter, event: { query?: string }): void {
  const typed = (event.query ?? "").trim();
  if (typed) searchOptions(f, typed);
  const query = typed.toLowerCase();
  const source = choicesForControl(f);
  suggestions[f.param] = query
    ? source.filter((option) =>
        `${option.label ?? option.value} ${option.value}`
          .toLowerCase()
          .includes(query),
      )
    : source;
}

function valueForFilter(f: ScopeFilter): string {
  return value(f);
}

function stopWatches(): void {
  for (const stop of stops.values()) stop();
  stops.clear();
  for (const handle of searchHandles.values()) clearTimeout(handle);
  searchHandles.clear();
}

function startWatch(f: ScopeFilter): void {
  stops.get(f.param)?.();
  stops.delete(f.param);
  if (!f.watchSource) return;
  stops.set(
    f.param,
    watchResource(
      props.connectionId,
      f.watchSource,
      {},
      (ev) => {
        if (!applyOptionEvent(f, ev)) void loadOptions();
      },
      { onResync: () => void loadOptions() },
    ),
  );
}

function startWatches(): void {
  stopWatches();
  for (const f of props.scope) startWatch(f);
}

watch(
  () => [props.connectionId, props.scope],
  () => {
    store.configure(props.connectionId, props.scope);
    void loadOptions();
    startWatches();
  },
  { immediate: true },
);

// Option lists are read under the other scope params (namespaces under the
// chosen context), so a change to any of them reloads the rest.
watch(
  () => ({ ...store.params(props.connectionId) }),
  (next, prev) => {
    const changed = new Set(
      [...Object.keys(next), ...Object.keys(prev)].filter(
        (param) => next[param] !== prev[param],
      ),
    );
    const stale = props.scope.filter(
      (f) =>
        (f.optionsSource || f.watchSource) &&
        [...changed].some((param) => param !== f.param),
    );
    if (!stale.length) return;
    void loadOptions(stale);
    for (const f of stale) startWatch(f);
  },
);

onUnmounted(stopWatches);
</script>

<template>
  <div class="flex min-w-0 flex-1 items-center gap-2">
    <div
      v-for="f in shownScope"
      :key="f.param"
      class="flex min-w-0 items-center gap-1.5"
    >
      <AppIcon
        v-if="f.icon"
        :icon="f.icon"
        :size="15"
        class="shrink-0 text-muted-color"
      />

      <label
        v-if="f.control === ScopeControl.Toggle"
        class="flex items-center gap-1.5 text-sm text-surface-600 dark:text-surface-300"
      >
        {{ f.options?.[0]?.label ?? f.label }}
        <ToggleSwitch
          :model-value="value(f) !== '' && value(f) === onValue(f)"
          :aria-label="f.label"
          @update:model-value="set(f, $event ? onValue(f) : '')"
        />
      </label>

      <div v-else class="w-52 max-w-full min-w-0 shrink">
        <InputText
          v-if="f.control === ScopeControl.Search"
          :model-value="value(f)"
          :placeholder="f.allLabel ?? f.label"
          :aria-label="f.label"
          class="w-full"
          @update:model-value="set(f, $event ?? '')"
        />

        <MultiSelect
          v-else-if="multiple(f) && f.control !== ScopeControl.AutoComplete"
          :model-value="members(f)"
          :options="loaded(f)"
          option-label="label"
          option-value="value"
          :filter="showSearch(f)"
          :filter-fields="OPTION_FILTER_FIELDS"
          :placeholder="f.allLabel ?? f.label"
          :loading="loading"
          :overlay-style="scopeControlOverlayStyle"
          :virtual-scroller-options="optionScroller(f)"
          :aria-label="f.label"
          @filter="searchOptions(f, String($event.value ?? ''))"
          @update:model-value="setMembers(f, $event)"
        >
          <template v-if="truncated[f.param]" #footer>
            <p class="px-3 py-2 text-xs text-muted-color">
              Showing first {{ MAX_OPTIONS }} — type to search
            </p>
          </template>
        </MultiSelect>

        <AutoComplete
          v-else-if="f.control === ScopeControl.AutoComplete"
          :model-value="autoCompleteValue(f)"
          :suggestions="suggestions[f.param] ?? choicesForControl(f)"
          option-label="label"
          dropdown
          complete-on-focus
          :multiple="multiple(f)"
          :force-selection="!f.allowCustom"
          :placeholder="f.allLabel ?? f.label"
          :loading="loading"
          :virtual-scroller-options="optionScroller(f)"
          :aria-label="f.label"
          @complete="complete(f, $event)"
          @update:model-value="setAutoCompleteValue(f, $event)"
        >
          <template v-if="truncated[f.param]" #footer>
            <p class="px-3 py-2 text-xs text-muted-color">
              Showing first {{ MAX_OPTIONS }} — type to search
            </p>
          </template>
        </AutoComplete>

        <Select
          v-else
          :model-value="value(f)"
          :options="choices(f)"
          option-label="label"
          option-value="value"
          :filter="showSearch(f)"
          :filter-fields="OPTION_FILTER_FIELDS"
          :placeholder="f.allLabel ?? f.label"
          :loading="loading"
          :overlay-style="scopeControlOverlayStyle"
          :virtual-scroller-options="optionScroller(f)"
          :aria-label="f.label"
          @filter="searchOptions(f, String($event.value ?? ''))"
          @update:model-value="set(f, $event ?? '')"
        >
          <template v-if="truncated[f.param]" #footer>
            <p class="px-3 py-2 text-xs text-muted-color">
              Showing first {{ MAX_OPTIONS }} — type to search
            </p>
          </template>
        </Select>
      </div>
    </div>
  </div>
</template>
