import { afterEach, describe, expect, it, vi } from "vitest";
import {
  endLayoutDrag,
  IDLE_END_MS,
  isLayoutDragging,
  onLayoutDragEnd,
  touchLayoutDrag,
} from "./layoutDrag";

describe("layoutDrag", () => {
  afterEach(() => {
    endLayoutDrag();
    vi.useRealTimers();
  });

  it("ends on pointerup and tells every listener once", () => {
    const ended = vi.fn();
    const stop = onLayoutDragEnd(ended);
    touchLayoutDrag();
    touchLayoutDrag();
    expect(isLayoutDragging()).toBe(true);
    window.dispatchEvent(new Event("pointerup"));
    window.dispatchEvent(new Event("pointerup"));
    expect(isLayoutDragging()).toBe(false);
    expect(ended).toHaveBeenCalledTimes(1);
    stop();
    touchLayoutDrag();
    endLayoutDrag();
    expect(ended).toHaveBeenCalledTimes(1);
  });

  it("ends by itself once moves stop for the idle window", () => {
    vi.useFakeTimers();
    const ended = vi.fn();
    const stop = onLayoutDragEnd(ended);
    touchLayoutDrag();
    vi.advanceTimersByTime(IDLE_END_MS - 10);
    touchLayoutDrag();
    vi.advanceTimersByTime(IDLE_END_MS - 10);
    expect(ended).not.toHaveBeenCalled();
    vi.advanceTimersByTime(10);
    expect(ended).toHaveBeenCalledTimes(1);
    expect(isLayoutDragging()).toBe(false);
    stop();
  });
});
