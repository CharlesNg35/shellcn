import type { PanelType } from "@/types/projection";

// These panels are as tall as their content; the others scroll inside a
// fixed-height card.
export const CONTENT_SIZED = new Set<PanelType>(["metrics", "object_detail"]);
