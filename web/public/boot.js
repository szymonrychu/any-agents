/* Applies the cached theme before first paint. Blocking, same origin, no inline script (CSP). The app writes the cache. */
(function () {
  var root = document.documentElement;
  try {
    var raw = localStorage.getItem("console.theme.cache.v1");
    if (raw) {
      var cache = JSON.parse(raw);
      var epaper = cache.contrast === "epaper";
      var dark = !epaper && (cache.scheme === "dark" || (cache.scheme !== "light" && window.matchMedia("(prefers-color-scheme: dark)").matches));
      var vars = dark ? cache.dark : cache.light;
      for (var name in vars) root.style.setProperty(name, vars[name]);
      root.style.colorScheme = dark ? "dark" : "light";
      root.dataset.theme = dark ? "dark" : "light";
      root.dataset.contrast = epaper ? "epaper" : "standard";
    }
  } catch (e) {
    /* the app applies the theme again */
  }
  if (new URLSearchParams(location.search).get("theme") === "epaper") {
    root.style.colorScheme = "light";
    root.dataset.theme = "light";
    root.dataset.contrast = "epaper";
  }
})();
