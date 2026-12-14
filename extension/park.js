// Park page: navigates onwards by itself on request. That way the visit of the first target page
// does not carry the mark "from an extension" in the history, as with chrome.tabs.update (P3).
chrome.runtime.onMessage.addListener((msg, sender, reply) => {
  if (!msg || !msg.go) return;
  chrome.tabs.getCurrent((t) => {
    if (!t || t.id !== msg.tabId) return;
    reply({ ok: true });
    location.assign(msg.go);
  });
  return true;
});
