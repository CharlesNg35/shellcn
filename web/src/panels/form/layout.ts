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

// midSentence lowers a label's first letter for use inside a sentence
// ("Add column", "Nullable, column 2") but keeps acronyms ("SSH key").
export function midSentence(label: string): string {
  const acronym = label.length > 1 && label[1] === label[1].toUpperCase();
  return acronym ? label : label.charAt(0).toLowerCase() + label.slice(1);
}
