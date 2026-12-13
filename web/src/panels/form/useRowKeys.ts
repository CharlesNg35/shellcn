import { ref, watch, type Ref } from "vue";

let seq = 0;
const nextKey = (): string => `row-${++seq}`;

// useRowKeys keeps a stable key per list row, outside the submitted value, so
// removing a middle row unmounts exactly that row instead of shifting nested
// field state (option fetches, secret-replace, map rows) onto its neighbours.
export function useRowKeys(length: Ref<number>) {
  const keys = ref<string[]>(Array.from({ length: length.value }, nextKey));

  watch(length, (n) => {
    if (keys.value.length === n) return;
    keys.value =
      n < keys.value.length
        ? keys.value.slice(0, n)
        : [
            ...keys.value,
            ...Array.from({ length: n - keys.value.length }, nextKey),
          ];
  });

  function append(): void {
    keys.value = [...keys.value, nextKey()];
  }

  function removeAt(index: number): void {
    keys.value = keys.value.filter((_, i) => i !== index);
  }

  // move keeps each row's key with its row, so its nested state moves too.
  function move(from: number, to: number): void {
    const next = keys.value.slice();
    next.splice(to, 0, ...next.splice(from, 1));
    keys.value = next;
  }

  return { keys, append, removeAt, move };
}
