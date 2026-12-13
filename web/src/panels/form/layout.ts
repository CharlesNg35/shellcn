import type { Field, Schema } from "@/types/projection";

function hasTable(field: Field): boolean {
  if (field.layout === "table") return true;
  return [...(field.fields ?? []), ...(field.item ? [field.item] : [])].some(
    hasTable,
  );
}

// A form with a table-layout field needs a wider dialog to show its columns.
export function needsWideDialog(schema: Schema | null | undefined): boolean {
  return Boolean(schema?.groups.some((g) => g.fields.some(hasTable)));
}
