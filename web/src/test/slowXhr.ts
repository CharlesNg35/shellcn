// An XMLHttpRequest stand-in whose upload stays in flight until the test
// finishes or aborts it.
export class SlowXHR {
  static instances: SlowXHR[] = [];
  readonly upload: {
    onprogress?: (event: ProgressEvent) => void;
    onload?: () => void;
  } = {};
  status = 200;
  statusText = "OK";
  responseText = '{"ok":true}';
  aborted = false;
  onload?: () => void;
  onerror?: () => void;
  onabort?: () => void;
  onloadend?: () => void;

  constructor() {
    SlowXHR.instances.push(this);
  }
  static get latest(): SlowXHR | undefined {
    return SlowXHR.instances.at(-1);
  }
  static reset(): void {
    SlowXHR.instances = [];
  }
  url = "";
  open(_method: string, url: string): void {
    this.url = url;
  }
  setRequestHeader(): void {}
  getResponseHeader(): string | null {
    return null;
  }
  send(): void {
    this.upload.onprogress?.({
      loaded: 4,
      total: 10,
      lengthComputable: true,
    } as ProgressEvent);
  }
  abort(): void {
    this.aborted = true;
    this.onabort?.();
    this.onloadend?.();
  }
  finishSending(): void {
    this.upload.onload?.();
  }
  respond(status = 200, body: unknown = { ok: true }): void {
    this.status = status;
    this.responseText = JSON.stringify(body);
    this.onload?.();
    this.onloadend?.();
  }
}
