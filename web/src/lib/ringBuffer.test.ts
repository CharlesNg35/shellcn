import { describe, expect, it } from "vitest";
import { RingBuffer } from "./ringBuffer";

describe("RingBuffer", () => {
  it("keeps insertion order below capacity", () => {
    const ring = new RingBuffer<number>(3);
    ring.push(1);
    ring.push(2);
    expect(ring.toArray()).toEqual([1, 2]);
    expect(ring.size).toBe(2);
  });

  it("drops the oldest items once full", () => {
    const ring = new RingBuffer<number>(3);
    for (let i = 1; i <= 7; i += 1) ring.push(i);
    expect(ring.toArray()).toEqual([5, 6, 7]);
    expect(ring.size).toBe(3);
  });

  it("stays bounded under a long stream", () => {
    const ring = new RingBuffer<number>(2000);
    for (let i = 0; i < 100_000; i += 1) ring.push(i);
    const items = ring.toArray();
    expect(items).toHaveLength(2000);
    expect(items[0]).toBe(98_000);
    expect(items.at(-1)).toBe(99_999);
  });

  it("clears to empty", () => {
    const ring = new RingBuffer<string>(2);
    ring.push("a");
    ring.clear();
    expect(ring.toArray()).toEqual([]);
    ring.push("b");
    expect(ring.toArray()).toEqual(["b"]);
  });

  it("reports the item a full push overwrote and shifts the oldest", () => {
    const ring = new RingBuffer<string>(2);
    expect(ring.push("a")).toBeUndefined();
    expect(ring.push("b")).toBeUndefined();
    expect(ring.push("c")).toBe("a");
    expect(ring.shift()).toBe("b");
    expect(ring.toArray()).toEqual(["c"]);
    expect(ring.push("d")).toBeUndefined();
    expect(ring.toArray()).toEqual(["c", "d"]);
    ring.shift();
    ring.shift();
    expect(ring.shift()).toBeUndefined();
    expect(ring.size).toBe(0);
  });

  it("rejects a non-positive capacity", () => {
    expect(() => new RingBuffer(0)).toThrow(RangeError);
  });
});
