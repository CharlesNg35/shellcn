import type { Page } from "@playwright/test";

export interface HeapSample {
  usedBytes: number;
  totalBytes: number;
}

// Chromium-only: forces a full GC, then reads the V8 heap of the page.
export async function measureHeap(page: Page): Promise<HeapSample> {
  const cdp = await page.context().newCDPSession(page);
  try {
    await cdp.send("HeapProfiler.collectGarbage");
    await cdp.send("HeapProfiler.collectGarbage");
    const { usedSize, totalSize } = await cdp.send("Runtime.getHeapUsage");
    return { usedBytes: usedSize, totalBytes: totalSize };
  } finally {
    await cdp.detach();
  }
}

export function megabytes(bytes: number): number {
  return Math.round((bytes / 1024 / 1024) * 10) / 10;
}

export interface DomCounters {
  nodes: number;
  listeners: number;
}

// Chromium-only: live DOM nodes and JS event listeners after a forced GC.
export async function measureDom(page: Page): Promise<DomCounters> {
  const cdp = await page.context().newCDPSession(page);
  try {
    await cdp.send("HeapProfiler.collectGarbage");
    const counters = await cdp.send("Memory.getDOMCounters");
    return { nodes: counters.nodes, listeners: counters.jsEventListeners };
  } finally {
    await cdp.detach();
  }
}

export interface MemorySample {
  heapMB: number;
  nodes: number;
  listeners: number;
  documents: number;
  detachedNodes: number;
}

// Chromium-only: after a forced GC, the heap plus the DOM counters that grow
// when views are not torn down (nodes, listeners, detached nodes).
export async function measureMemory(page: Page): Promise<MemorySample> {
  const heap = await measureHeap(page);
  const cdp = await page.context().newCDPSession(page);
  try {
    const counters = await cdp.send("Memory.getDOMCounters");
    const { detachedNodes } = await cdp.send("DOM.getDetachedDomNodes");
    return {
      heapMB: megabytes(heap.usedBytes),
      nodes: counters.nodes,
      listeners: counters.jsEventListeners,
      documents: counters.documents,
      detachedNodes: detachedNodes.length,
    };
  } finally {
    await cdp.detach();
  }
}
