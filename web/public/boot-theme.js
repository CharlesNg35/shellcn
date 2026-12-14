// Applies the stored or system theme before first paint, so neither the splash
// nor the app flashes the wrong scheme. Mirrors useTheme's logic.
(function () {
  try {
    var t = localStorage.getItem("shellcn.theme");
    var dark =
      t === "dark" ||
      (t !== "light" &&
        window.matchMedia &&
        matchMedia("(prefers-color-scheme: dark)").matches);
    if (dark) document.documentElement.classList.add("dark");
  } catch (e) {}
})();
