// A failed entry chunk never runs the app's own chunk-error handling, so the
// boot guard lives outside the bundle. Same policy as src/lib/chunkErrors.ts:
// reload once, then show the error with Retry.
(function (w) {
  var KEY = "shellcn:chunk-reload";
  var GUARD_MS = 60000;
  var SLOW_MS = 8000;
  var WAIT_MS = 30000;
  var RECENT_MS = 10000;
  var d = w.document;
  var failed = false;
  function splash() {
    return d.getElementById("boot-splash");
  }
  function reloadedRecently() {
    try {
      var at = Number(w.sessionStorage.getItem(KEY) || 0);
      return Date.now() - at < GUARD_MS;
    } catch (e) {
      return true;
    }
  }
  function fail(mayReload) {
    if (failed || !splash()) return;
    failed = true;
    if (mayReload && !reloadedRecently()) {
      try {
        w.sessionStorage.setItem(KEY, String(Date.now()));
        w.location.reload();
        return;
      } catch (e) {}
    }
    splash().setAttribute("data-failed", "");
    var retry = d.getElementById("boot-retry");
    retry.addEventListener("click", function () {
      try {
        w.sessionStorage.removeItem(KEY);
      } catch (e) {}
      w.location.reload();
    });
    retry.focus();
  }
  w.addEventListener(
    "error",
    function (e) {
      var t = e.target;
      if (!t || !t.tagName) return;
      if (
        t.tagName === "SCRIPT" ||
        (t.tagName === "LINK" && /stylesheet|modulepreload/.test(t.rel))
      )
        fail(true);
    },
    true,
  );
  // Files still arriving mean a slow link, not a hang: keep waiting
  // rather than offer a Retry that would restart them.
  function arriving() {
    try {
      var now = w.performance.now();
      var list = w.performance.getEntriesByType("resource");
      for (var i = 0; i < list.length; i++) {
        if (now - list[i].responseEnd < RECENT_MS) return true;
      }
    } catch (e) {}
    return false;
  }
  function watch() {
    if (arriving()) {
      w.setTimeout(watch, RECENT_MS);
      return;
    }
    fail(false);
  }
  w.setTimeout(function () {
    if (failed || !splash()) return;
    splash().setAttribute("data-slow", "");
    d.getElementById("boot-slow").textContent =
      "Still loading… the connection is slow.";
  }, SLOW_MS);
  w.setTimeout(watch, WAIT_MS);
})(window);
