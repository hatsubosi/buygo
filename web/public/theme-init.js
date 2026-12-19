// Puts the colour set on <html> before the first paint, so a reload never
// flashes the other one. A file of its own because the site's CSP allows no
// inline script. The same rule as core/layout/theme.ts, which takes over once
// the app runs: the choice kept on this device, else the device's own setting.
(function () {
  var choice = null;
  try {
    choice = localStorage.getItem('buygo.theme');
  } catch (e) {
    // Storage blocked: follow the device.
  }
  var dark =
    choice === 'dark' ||
    (choice !== 'light' && window.matchMedia('(prefers-color-scheme: dark)').matches);
  document.documentElement.dataset.theme = dark ? 'dark' : 'light';
})();
