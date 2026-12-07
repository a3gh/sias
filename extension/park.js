// Park-Seite: navigiert auf Zuruf selbst weiter. So trägt der Besuch der ersten Zielseite in der
// History nicht die Kennung „von einer Erweiterung“, wie bei chrome.tabs.update (P3).
chrome.runtime.onMessage.addListener((msg, sender, reply) => {
  if (!msg || !msg.go) return;
  chrome.tabs.getCurrent((t) => {
    if (!t || t.id !== msg.tabId) return;
    reply({ ok: true });
    location.assign(msg.go);
  });
  return true;
});
