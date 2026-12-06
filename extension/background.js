// Erweiterung im Rausch-Profil (Stufe S2). Sie führt ausschließlich Befehle des sias-Daemons aus,
// den sie über Native Messaging erreicht. Ohne Daemon tut sie nichts.
//
// Sicherheitsregel (Kill-Switch): Bricht die Verbindung zum Daemon ab, schließt die Erweiterung
// sofort alle Fenster, die sie geöffnet hat, und erzeugt keinen weiteren Request.

const HOST = "local.reading.helper";
const BUILD = 8; // bei jeder Änderung erhöhen; sias lädt die Erweiterung bei Abweichung neu

const PARK = chrome.runtime.getURL("park.html");

let port = null;
const owned = new Set(); // Fenster-IDs, die diese Erweiterung geöffnet hat
const ownedTab = new Map(); // Fenster-ID → der eine Tab, den die Erweiterung darin steuert

const isPark = (u) => !!u && u.startsWith(PARK);
// sias startet das Profil mit park.html?t=<Zeitstempel>. Ältere Park-Seiten stammen aus einer
// wiederhergestellten Sitzung und gehören dem Nutzer.
function launchTime(u) {
  try {
    return Number(new URL(u).searchParams.get("t")) || 0;
  } catch (_) {
    return 0;
  }
}
function freshLaunch(u) {
  const t = launchTime(u);
  return t > 0 && Math.abs(Date.now() - t) < 60000;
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

// Schutz 1: Alte Park-Fenster (versteckt durch die i3-Regel, z. B. von Brave wiederhergestellt).
// Öffnet der Nutzer das Profil, werden sie durch ein normales, sichtbares Fenster ersetzt.
// Startet gerade sias (es gibt eine frische Park-Seite), werden sie nur still geschlossen –
// ein sichtbares Fenster würde dem Nutzer mitten in der Arbeit den Fokus nehmen.
async function fixStrayParks() {
  const ws = await chrome.windows.getAll({ populate: true });
  const urlsOf = (w) => (w.tabs || []).map((t) => t.pendingUrl || t.url || "");
  const siasStarting = ws.some((w) => urlsOf(w).some((u) => isPark(u) && freshLaunch(u)));
  for (const w of ws) {
    const urls = urlsOf(w);
    if (owned.has(w.id) || urls.length === 0) continue;
    if (urls.every(isPark) && !urls.some(freshLaunch)) {
      if (!siasStarting) await chrome.windows.create({ url: "chrome://newtab/", focused: true });
      try { await chrome.windows.remove(w.id); } catch (_) {}
    }
  }
}

// Schutz 2: Öffnet sich in einem Rausch-Fenster ein Tab, den die Erweiterung nicht angelegt hat
// (z. B. ein externer Link), gehört das Fenster ab sofort dem Nutzer: eigenen Tab schließen,
// Fenster freigeben und sias melden, damit es das Fenster sichtbar macht.
chrome.tabs.onCreated.addListener(async (tab) => {
  if (isPark(tab.pendingUrl || tab.url)) connect(); // sias startet (auch als Tab in offenem Fenster)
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

// Startfenster von sias (mit frischer Park-Seite entstanden) – gemerkt über Neustarts des
// Service-Workers hinweg, weil Brave die Park-Seite später durch eine andere Seite ersetzen kann.
async function launchWindows() {
  const r = await chrome.storage.session.get("launch");
  return new Set(r.launch || []);
}
async function markLaunch(id, on) {
  const set = await launchWindows();
  if (on) set.add(id); else set.delete(id);
  await chrome.storage.session.set({ launch: [...set] });
}

// Aufwachen: beim Start des Profils und wenn ein Fenster geöffnet wird (sias öffnet das Profil).
chrome.runtime.onStartup.addListener(() => { connect(); setTimeout(fixStrayParks, 800); });
chrome.runtime.onInstalled.addListener(connect);
chrome.windows.onCreated.addListener((w) => {
  connect();
  setTimeout(async () => {
    try {
      const tabs = await chrome.tabs.query({ windowId: w.id });
      const urls = tabs.map((t) => t.pendingUrl || t.url || "");
      if (!owned.has(w.id) && urls.length > 0 && urls.every(isPark) && urls.some(freshLaunch)) await markLaunch(w.id, true);
    } catch (_) {}
    fixStrayParks();
  }, 800);
});
chrome.windows.onRemoved.addListener((id) => { owned.delete(id); ownedTab.delete(id); markLaunch(id, false); });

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
        // Schließt nur, was sias selbst geöffnet hat: Park-Seiten, gestartet ab msg.since
        // (Startzeitpunkt der Sitzung), und gemerkte Startfenster. Besteht ein Fenster nur
        // daraus, wird es ganz geschlossen, sonst nur die Park-Tabs. Fenster und Tabs des
        // Nutzers bleiben unangetastet.
        const ws = await chrome.windows.getAll({ populate: true });
        const launch = await launchWindows();
        const mine = (u) => isPark(u) && (msg.since ? launchTime(u) >= msg.since : freshLaunch(u));
        let n = 0;
        for (const w of ws) {
          if (owned.has(w.id)) continue;
          const tabs = w.tabs || [];
          const parks = tabs.filter((t) => mine(t.pendingUrl || t.url || ""));
          if (launch.has(w.id) || (tabs.length > 0 && parks.length === tabs.length)) {
            try { await chrome.windows.remove(w.id); n++; } catch (_) {}
          } else if (parks.length > 0) {
            try { await chrome.tabs.remove(parks.map((t) => t.id)); n++; } catch (_) {}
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
