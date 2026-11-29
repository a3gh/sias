// Erweiterung im Rausch-Profil (Stufe S2). Sie führt ausschließlich Befehle des sias-Daemons aus,
// den sie über Native Messaging erreicht. Ohne Daemon tut sie nichts.
//
// Sicherheitsregel (Kill-Switch): Bricht die Verbindung zum Daemon ab, schließt die Erweiterung
// sofort alle Fenster, die sie geöffnet hat, und erzeugt keinen weiteren Request.

const HOST = "local.reading.helper";
const BUILD = 3; // bei jeder Änderung erhöhen; sias lädt die Erweiterung bei Abweichung neu

const PARK = chrome.runtime.getURL("park.html");

let port = null;
const owned = new Set(); // Fenster-IDs, die diese Erweiterung geöffnet hat
const ownedTab = new Map(); // Fenster-ID → der eine Tab, den die Erweiterung darin steuert

const isPark = (u) => !!u && u.startsWith(PARK);
// sias startet das Profil mit park.html?t=<Zeitstempel>. Ältere Park-Seiten stammen aus einer
// wiederhergestellten Sitzung und gehören dem Nutzer.
function freshLaunch(u) {
  try {
    const t = Number(new URL(u).searchParams.get("t"));
    return t > 0 && Math.abs(Date.now() - t) < 60000;
  } catch (_) {
    return false;
  }
}

function connect() {
  if (port) return;
  try {
    port = chrome.runtime.connectNative(HOST);
  } catch (e) {
    port = null;
    return;
  }
  port.onMessage.addListener(onCommand);
  port.onDisconnect.addListener(() => {
    port = null;
    closeOwned();
  });
  send({ event: "hello", version: chrome.runtime.getManifest().version, build: BUILD });
}

function send(msg) {
  if (port) port.postMessage(msg);
}

async function closeOwned() {
  for (const id of [...owned]) {
    try { await chrome.windows.remove(id); } catch (_) {}
    owned.delete(id);
    ownedTab.delete(id);
  }
}

// Schutz 1: Wiederhergestellte Park-Fenster (versteckt durch die i3-Regel) durch ein normales,
// sichtbares Fenster ersetzen — der Nutzer wollte das Profil öffnen.
async function fixStrayParks() {
  const ws = await chrome.windows.getAll({ populate: true });
  for (const w of ws) {
    if (owned.has(w.id) || !w.tabs || w.tabs.length === 0) continue;
    const urls = w.tabs.map((t) => t.pendingUrl || t.url || "");
    if (urls.every(isPark) && !urls.some(freshLaunch)) {
      await chrome.windows.create({ url: "chrome://newtab/", focused: true });
      try { await chrome.windows.remove(w.id); } catch (_) {}
    }
  }
}

// Schutz 2: Öffnet sich in einem Rausch-Fenster ein Tab, den die Erweiterung nicht angelegt hat
// (z. B. ein externer Link), gehört das Fenster ab sofort dem Nutzer: eigenen Tab schließen,
// Fenster freigeben und sias melden, damit es das Fenster sichtbar macht.
chrome.tabs.onCreated.addListener(async (tab) => {
  const wid = tab.windowId;
  if (!owned.has(wid) || ownedTab.get(wid) === tab.id) return;
  const ours = ownedTab.get(wid);
  owned.delete(wid);
  ownedTab.delete(wid);
  if (ours !== undefined) {
    try { await chrome.tabs.remove(ours); } catch (_) {}
  }
  send({ event: "foreign", windowId: wid });
});

// Aufwachen: beim Start des Profils und wenn ein Fenster geöffnet wird (sias öffnet das Profil).
chrome.runtime.onStartup.addListener(() => { connect(); setTimeout(fixStrayParks, 800); });
chrome.runtime.onInstalled.addListener(connect);
chrome.windows.onCreated.addListener(() => { connect(); setTimeout(fixStrayParks, 800); });
chrome.windows.onRemoved.addListener((id) => { owned.delete(id); ownedTab.delete(id); });

function waitComplete(tabId, timeoutMs) {
  return new Promise((resolve) => {
    let done = false;
    const finish = (ok) => {
      if (done) return;
      done = true;
      chrome.tabs.onUpdated.removeListener(listener);
      clearTimeout(timer);
      resolve(ok);
    };
    const listener = (id, info) => {
      if (id === tabId && info.status === "complete") finish(true);
    };
    const timer = setTimeout(() => finish(false), timeoutMs);
    chrome.tabs.onUpdated.addListener(listener);
    chrome.tabs.get(tabId).then((t) => { if (t.status === "complete" && t.url && t.url !== "about:blank") finish(true); }).catch(() => finish(false));
  });
}

// --- Seitenfunktionen (laufen im Kontext der Seite) ---

function pageLinks() {
  const out = [];
  const seen = new Set();
  for (const a of document.querySelectorAll("a[href]")) {
    const href = a.href;
    if (!href.startsWith("http") || seen.has(href)) continue;
    const r = a.getBoundingClientRect();
    const st = getComputedStyle(a);
    if (r.width < 2 || r.height < 2 || st.visibility === "hidden" || st.display === "none") continue;
    seen.add(href);
    out.push({ href, text: (a.innerText || a.title || "").trim().slice(0, 120) });
    if (out.length >= 400) break;
  }
  return { url: location.href, title: document.title, links: out, lang: document.documentElement.lang || "", visibility: document.visibilityState, focus: document.hasFocus() };
}

async function pageScroll(steps, minDelay, maxDelay) {
  for (let i = 0; i < steps; i++) {
    const dy = Math.round(window.innerHeight * (0.3 + Math.random() * 0.6));
    window.scrollBy({ top: Math.random() < 0.1 ? -dy / 2 : dy, behavior: "smooth" });
    await new Promise((r) => setTimeout(r, minDelay + Math.random() * (maxDelay - minDelay)));
    if (window.innerHeight + window.scrollY >= document.body.scrollHeight - 5) break;
  }
  return { y: window.scrollY, h: document.body.scrollHeight };
}

function pageClick(href) {
  for (const a of document.querySelectorAll("a[href]")) {
    if (a.href === href) {
      a.scrollIntoView({ block: "center", behavior: "smooth" });
      a.removeAttribute("target"); // im selben Tab bleiben
      setTimeout(() => a.click(), 400 + Math.random() * 600);
      return true;
    }
  }
  return false;
}

async function inPage(tabId, func, args = []) {
  const [res] = await chrome.scripting.executeScript({ target: { tabId }, func, args });
  return res ? res.result : null;
}

// --- Befehle des Daemons ---

async function onCommand(msg) {
  const reply = (data) => send({ id: msg.id, ok: true, ...data });
  const fail = (e) => send({ id: msg.id, ok: false, error: String(e && e.message ? e.message : e) });
  try {
    switch (msg.cmd) {
      case "open": {
        // Zuerst eine leere Seite mit festem Titel: die i3-Regel erkennt das Fenster daran
        // und legt es ins Scratchpad, bevor es sichtbar wird. Erst dann die Zielseite laden.
        const w = await chrome.windows.create({ url: chrome.runtime.getURL("park.html"), focused: false, state: "normal", width: 1366, height: 768 });
        owned.add(w.id);
        const tab = w.tabs[0];
        ownedTab.set(w.id, tab.id);
        await chrome.tabs.update(tab.id, { muted: true });
        await new Promise((r) => setTimeout(r, 400));
        await chrome.tabs.update(tab.id, { url: msg.url });
        const loaded = await waitComplete(tab.id, msg.timeout || 30000);
        return reply({ windowId: w.id, tabId: tab.id, loaded });
      }
      case "navigate": {
        await chrome.tabs.update(msg.tabId, { url: msg.url });
        return reply({ loaded: await waitComplete(msg.tabId, msg.timeout || 30000) });
      }
      case "click": {
        const clicked = await inPage(msg.tabId, pageClick, [msg.href]);
        if (!clicked) return reply({ clicked: false, loaded: false });
        await new Promise((r) => setTimeout(r, 1200));
        return reply({ clicked: true, loaded: await waitComplete(msg.tabId, msg.timeout || 30000) });
      }
      case "links":
        return reply(await inPage(msg.tabId, pageLinks));
      case "scroll":
        return reply(await inPage(msg.tabId, pageScroll, [msg.steps || 5, msg.minDelay || 800, msg.maxDelay || 3000]));
      case "back":
        await chrome.tabs.goBack(msg.tabId);
        return reply({ loaded: await waitComplete(msg.tabId, msg.timeout || 30000) });
      case "closeOthers": {
        // Schließt nur Startfenster, die sias selbst geöffnet hat (frische Park-Seite).
        // Fenster des Nutzers bleiben unangetastet.
        const ws = await chrome.windows.getAll({ populate: true });
        let n = 0;
        for (const w of ws) {
          if (owned.has(w.id)) continue;
          const urls = (w.tabs || []).map((t) => t.pendingUrl || t.url || "");
          if (urls.length > 0 && urls.every(isPark) && urls.some(freshLaunch)) {
            await chrome.windows.remove(w.id);
            n++;
          }
        }
        return reply({ closed: n });
      }
      case "close":
        if (owned.has(msg.windowId)) {
          await chrome.windows.remove(msg.windowId);
          owned.delete(msg.windowId);
          ownedTab.delete(msg.windowId);
        }
        return reply({});
      case "reload":
        // Neuen Code der Erweiterung von der Platte laden (nach Updates).
        reply({});
        setTimeout(() => chrome.runtime.reload(), 100);
        return;
      case "closeAll":
        await closeOwned();
        return reply({});
      case "windows": {
        const ws = await chrome.windows.getAll();
        return reply({ windows: ws.map((w) => ({ id: w.id, owned: owned.has(w.id) })) });
      }
      default:
        return fail("unbekannter Befehl " + msg.cmd);
    }
  } catch (e) {
    fail(e);
  }
}

connect();
