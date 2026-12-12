import { greeting } from "./greeting";

function show(id: string, value: string): void {
  const el = document.getElementById(id);
  if (el) el.textContent = value;
}

async function serviceWorker(): Promise<string> {
  const sw = navigator.serviceWorker;
  await sw.register("/sw.js");
  await sw.ready;
  if (!sw.controller) {
    await new Promise((resolve) =>
      sw.addEventListener("controllerchange", resolve, { once: true }),
    );
  }
  return (await fetch("/sw-ping")).text();
}

show("module", greeting());
fetch("/api/ping")
  .then((r) => r.json() as Promise<{ pong?: boolean }>)
  .then((body) => show("fetch", body.pong ? "pong" : "bad body"))
  .catch((e: unknown) => show("fetch", `error ${String(e)}`));
try {
  localStorage.setItem("spa", "kept");
  show("storage", localStorage.getItem("spa") ?? "missing");
} catch (e) {
  show("storage", `error ${String(e)}`);
}
serviceWorker()
  .then((text) => show("sw", text))
  .catch((e: unknown) => show("sw", `error ${String(e)}`));
