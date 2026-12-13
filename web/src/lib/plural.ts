import type { Noun } from "@/types/projection";

export const ITEM: Noun = { one: "item", other: "items" };

const rules = new Intl.PluralRules("en-US");

export function nounFor(count: number, noun: Noun = ITEM): string {
  return rules.select(count) === "one" ? noun.one : noun.other;
}

// countNoun reads "1 session", "3 sessions" or, without a noun, "3 items".
export function countNoun(count: number, noun: Noun = ITEM): string {
  return `${count} ${nounFor(count, noun)}`;
}
