export interface LifecycleNotice {
  summary: string;
  detail?: string;
}

type NoticeListener = (notice: LifecycleNotice) => void;

const listeners = new Set<NoticeListener>();

export function announceLifecycle(notice: LifecycleNotice): void {
  for (const listener of listeners) listener(notice);
}

export function onLifecycleNotice(listener: NoticeListener): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}
