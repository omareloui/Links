// Runs synchronously in <head> to apply the system color scheme before first paint.
(function () {
  var media = window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)");

  function apply(isDark) {
    document.documentElement.setAttribute("theme", isDark ? "dark" : "");
    var icon = document.querySelector("link[rel='icon']");
    if (icon) icon.href = "/static/images/favicon-" + (isDark ? "dark" : "light") + ".svg";
  }

  apply(media ? media.matches : true);
  if (media) media.addEventListener("change", function (e) { apply(e.matches); });
  // The favicon <link> is parsed after this script, so re-apply once the head is ready.
  document.addEventListener("DOMContentLoaded", function () { apply(media ? media.matches : true); });
})();
