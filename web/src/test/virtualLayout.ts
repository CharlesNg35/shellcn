import { afterAll, beforeAll, vi } from "vitest";

// jsdom has no layout, so a virtualized list measures a zero-height viewport
// and renders nothing. Give elements marked as the viewport a fixed height and
// every other element one row height.
export function useVirtualLayout(
  viewportTest: string,
  viewportHeight: number,
  rowHeight = 18,
): void {
  let restore: (() => void)[] = [];
  beforeAll(() => {
    const height = function (this: HTMLElement): number {
      return this.dataset.test === viewportTest ? viewportHeight : rowHeight;
    };
    const rect = vi
      .spyOn(HTMLElement.prototype, "getBoundingClientRect")
      .mockImplementation(function (this: HTMLElement) {
        const h = height.call(this);
        return {
          width: 800,
          height: h,
          top: 0,
          left: 0,
          right: 800,
          bottom: h,
          x: 0,
          y: 0,
          toJSON() {},
        } as DOMRect;
      });
    const props = (["clientHeight", "offsetHeight"] as const).map((prop) => {
      const original = Object.getOwnPropertyDescriptor(
        HTMLElement.prototype,
        prop,
      );
      Object.defineProperty(HTMLElement.prototype, prop, {
        configurable: true,
        get: height,
      });
      return () => {
        if (original) {
          Object.defineProperty(HTMLElement.prototype, prop, original);
        }
      };
    });
    restore = [() => rect.mockRestore(), ...props];
  });
  afterAll(() => restore.forEach((fn) => fn()));
}
