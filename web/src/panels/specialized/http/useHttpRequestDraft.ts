import { computed, ref, watch, type Ref } from "vue";
import type { HTTPClientConfig } from "@/types/projection";
import {
  DEFAULT_METHODS,
  buildUrl,
  newRow,
  syncParamsFromUrl,
  type HTTPRequestDraft,
  type KeyValueRow,
} from "./httpRequestModel";

const DEFAULT_HEADERS = [{ key: "Content-Type", value: "application/json" }];

export function useHttpRequestDraft(
  config: () => HTTPClientConfig | undefined,
) {
  const method = ref("GET");
  const url = ref("");
  const params = ref<KeyValueRow[]>([]);
  const headers = ref<KeyValueRow[]>([]);
  const body = ref("");

  const methods = computed(() => {
    const declared = config()?.methods?.filter(Boolean);
    return declared?.length ? declared : DEFAULT_METHODS;
  });

  function reset(): void {
    const c = config();
    const declared = c?.defaultMethod?.toUpperCase();
    method.value =
      declared && methods.value.includes(declared)
        ? declared
        : (methods.value[0] ?? "GET");
    url.value = c?.defaultUrl ?? "";
    params.value = syncParamsFromUrl(url.value, []);
    const seed = c?.defaultHeaders?.length ? c.defaultHeaders : DEFAULT_HEADERS;
    headers.value = seed.map((h) => newRow(h.key, h.value));
    body.value = c?.defaultBody ?? "";
  }

  function setUrl(next: string): void {
    url.value = next;
    params.value = syncParamsFromUrl(next, params.value);
  }

  function setParams(next: KeyValueRow[]): void {
    params.value = next;
    url.value = buildUrl(url.value, next);
  }

  function setHeaders(next: KeyValueRow[]): void {
    headers.value = next;
  }

  watch(
    () => {
      const c = config();
      return JSON.stringify([
        c?.methods,
        c?.defaultMethod,
        c?.defaultUrl,
        c?.defaultHeaders,
        c?.defaultBody,
      ]);
    },
    reset,
    { immediate: true },
  );

  const draft = computed<HTTPRequestDraft>(() => ({
    method: method.value,
    url: url.value,
    headers: headers.value,
    body: body.value,
  }));

  return {
    method,
    methods,
    url: url as Readonly<Ref<string>>,
    params: params as Readonly<Ref<KeyValueRow[]>>,
    headers: headers as Readonly<Ref<KeyValueRow[]>>,
    body,
    draft,
    setUrl,
    setParams,
    setHeaders,
    reset,
  };
}
