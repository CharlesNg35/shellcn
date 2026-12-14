// Runs on the proxy origin. It announces itself to the window that opened or
// framed it, takes a code only from that window, redeems it same-origin with
// the sender's origin, and drops its opener before loading the proxied app, so
// the app can never reach the ShellCN window.
(() => {
  const next = new URL(location.href).searchParams.get("next");
  const host = window.opener || (window.parent !== window ? window.parent : null);
  const note = document.getElementById("note");
  const fail = () => {
    note.textContent = "This proxied app needs to be opened again from ShellCN.";
  };
  if (!host || !next) return fail();
  let taken = false;
  const timer = setTimeout(() => taken || fail(), 15000);
  addEventListener("message", async (event) => {
    const data = event.data;
    if (taken || event.source !== host || !data || data.type !== "shellcn.proxy-auth.code" || typeof data.code !== "string") return;
    taken = true;
    clearTimeout(timer);
    try {
      const res = await fetch(location.pathname, {
        method: "POST",
        credentials: "same-origin",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ code: data.code, origin: event.origin, next }),
      });
      if (!res.ok) return fail();
      window.opener = null;
      location.replace(next);
    } catch {
      fail();
    }
  });
  host.postMessage({ type: "shellcn.proxy-auth.ready" }, "*");
})();
