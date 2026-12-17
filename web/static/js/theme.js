// The UI is dark only; the favicon still follows the system scheme so it shows on the tab bar.
(function () {
  var media = window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)");

  function apply() {
    var isDark = media ? media.matches : true;
    var icon = document.querySelector("link[rel='icon']");
    if (icon) icon.href = "/static/images/favicon-" + (isDark ? "dark" : "light") + ".svg";
  }

  if (media) media.addEventListener("change", apply);
  // The favicon <link> is parsed after this script, so apply once the head is ready.
  document.addEventListener("DOMContentLoaded", apply);
})();
