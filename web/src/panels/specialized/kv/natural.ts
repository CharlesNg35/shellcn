// Natural key order, as the server lists a page: user:2 before user:10.
const collator = new Intl.Collator(undefined, { numeric: true });

export function naturalCompare(a: string, b: string): number {
  return collator.compare(a, b);
}
