<script setup lang="ts">
import {
  computed,
  ref,
  shallowRef,
  useAttrs,
  watch,
  watchEffect,
  type Component,
} from "vue";
import { sanitizeSvg } from "./svgSanitizer";
import {
  FALLBACK_ICON,
  cachedLucideIcon,
  fallbackIcon,
  loadLucideIcon,
  onlineReturns,
} from "./lucideIconRegistry";
import type { Icon } from "../types/projection";

defineOptions({ inheritAttrs: false });

const attrs = useAttrs();
// aria-label is only allowed on a span that has a role.
const role = computed(() =>
  typeof attrs.role === "string"
    ? attrs.role
    : attrs["aria-label"]
      ? "img"
      : undefined,
);

const props = withDefaults(
  defineProps<{
    icon?: Icon | null;
    size?: number;
    fallback?: string;
    loading?: boolean;
  }>(),
  { icon: null, size: 18, fallback: FALLBACK_ICON, loading: false },
);

const imgFailed = ref(false);

// Bound inline SVG markup so a hostile manifest can't ship a huge payload.
const MAX_SVG_BYTES = 64 * 1024;

const resolvedIcon = computed<Icon | null>(() =>
  props.loading
    ? { type: "lucide", value: "loader-circle" }
    : (props.icon ?? null),
);

const kind = computed(() => {
  const t = resolvedIcon.value?.type;
  const v = resolvedIcon.value?.value;
  if (!t || !v) return "glyph";
  if ((t === "url" || t === "base64") && !imgFailed.value) {
    const safe =
      t === "base64" ? v.startsWith("data:image/") : v.startsWith("https://");
    return safe ? "image" : "glyph";
  }
  if (t === "emoji") return "emoji";
  if (t === "svg") return safeSvg.value ? "svg" : "glyph";
  return "glyph";
});

// A glyph's value is a Lucide name. Icons outside the core set are fetched on
// demand; until then the fallback glyph holds the same box, so nothing shifts.
const glyphName = computed(() =>
  resolvedIcon.value?.type === "lucide"
    ? resolvedIcon.value.value
    : props.fallback,
);

const fallbackGlyph = (): Component =>
  cachedLucideIcon(props.fallback) ?? fallbackIcon;

const glyphComponent = shallowRef<Component>(
  cachedLucideIcon(glyphName.value) ?? fallbackGlyph(),
);
const glyphLoading = ref(false);

async function showGlyph(name: string): Promise<void> {
  const cached = cachedLucideIcon(name);
  if (cached) {
    glyphComponent.value = cached;
    glyphLoading.value = false;
    return;
  }
  glyphComponent.value = fallbackGlyph();
  glyphLoading.value = true;
  const loaded =
    (await loadLucideIcon(name)) ?? (await loadLucideIcon(props.fallback));
  if (name !== glyphName.value) return;
  glyphComponent.value = loaded ?? fallbackIcon;
  glyphLoading.value = false;
}

watch(glyphName, showGlyph, { immediate: true });

// An icon chunk that failed while offline is fetched again once the browser is
// back online, instead of keeping the fallback until the icon remounts.
watch(onlineReturns(), () => {
  if (!cachedLucideIcon(glyphName.value)) void showGlyph(glyphName.value);
});

// Raw inline SVG is sanitized before it is ever injected into the DOM; until
// it is, the fallback glyph holds the box.
const safeSvg = ref("");
const svgSource = computed(() =>
  !props.loading && props.icon?.type === "svg" ? props.icon.value : "",
);
watch(
  svgSource,
  async (v) => {
    if (!v || v.length > MAX_SVG_BYTES) {
      safeSvg.value = "";
      return;
    }
    let clean = "";
    try {
      clean = await sanitizeSvg(v);
    } catch {
      // The sanitizer chunk failed to load; the fallback glyph stays.
    }
    if (svgSource.value === v) safeSvg.value = clean;
  },
  { immediate: true },
);

// Render into a shadow root so a manifest SVG's <style>, classes and ids stay
// scoped to this one icon instead of leaking across every inline SVG on the page.
const svgHost = ref<HTMLElement | null>(null);
const SVG_SHADOW_STYLE =
  ":host{display:inline-flex;width:100%;height:100%;line-height:0}svg{width:100%;height:100%;display:block}";

watchEffect(
  () => {
    const markup = safeSvg.value;
    const host = svgHost.value;
    if (!host) return;
    const root = host.shadowRoot ?? host.attachShadow({ mode: "open" });
    root.innerHTML = markup
      ? `<style>${SVG_SHADOW_STYLE}</style>${markup}`
      : "";
  },
  { flush: "post" },
);
</script>

<template>
  <span
    v-bind="attrs"
    :role="role"
    class="inline-flex shrink-0 items-center justify-center"
    :style="{ width: `${size}px`, height: `${size}px` }"
  >
    <component
      :is="glyphComponent"
      v-if="kind === 'glyph'"
      :size="size"
      :stroke-width="2"
      :class="{ 'animate-spin': loading, 'opacity-30': glyphLoading }"
      aria-hidden="true"
    />
    <span
      v-else-if="kind === 'emoji'"
      :style="{ fontSize: `${size}px`, lineHeight: 1 }"
      role="img"
    >
      {{ resolvedIcon?.value }}
    </span>
    <span
      v-else-if="kind === 'svg'"
      ref="svgHost"
      class="app-icon-svg inline-flex"
      :style="{ width: `${size}px`, height: `${size}px` }"
      aria-hidden="true"
    />
    <img
      v-else-if="kind === 'image'"
      :src="resolvedIcon?.value"
      :width="size"
      :height="size"
      alt=""
      class="object-contain"
      :style="{ maxWidth: `${size}px`, maxHeight: `${size}px` }"
      @error="imgFailed = true"
    />
  </span>
</template>
