// Erweiterung im Rausch-Profil (Stufe S2). Sie führt ausschließlich Befehle des sias-Daemons aus,
// den sie über Native Messaging erreicht. Ohne Daemon tut sie nichts.
//
// Sicherheitsregel (Kill-Switch): Bricht die Verbindung zum Daemon ab, schließt die Erweiterung
// sofort alle Fenster, die sie geöffnet hat, und erzeugt keinen weiteren Request.

const HOST = "local.reading.helper";
const BUILD = 39; // bei jeder Änderung erhöhen; sias lädt die Erweiterung bei Abweichung neu

const PARK = chrome.runtime.getURL("park.html");

let port = null;
const owned = new Set(); // Fenster-IDs, die diese Erweiterung geöffnet hat
const ownedTabs = new Map(); // Fenster-ID → Set der Tabs, die die Erweiterung darin angelegt hat (F-N4)
const allowOf = new Map(); // Fenster-ID → Positivliste, gilt für jeden Tab des Fensters
let creating = 0; // eigene Tabs, die gerade angelegt werden (vor onCreated, siehe Schutz 2)
const ownTab = (wid, tid) => { if (!ownedTabs.has(wid)) ownedTabs.set(wid, new Set()); ownedTabs.get(wid).add(tid); };
const isOwnTab = (wid, tid) => ownedTabs.has(wid) && ownedTabs.get(wid).has(tid);

const isPark = (u) => !!u && u.startsWith(PARK);

// go navigiert tabId nach url wie ein Klick im Seitenkontext (location.assign). Über
// chrome.tabs.update bekämen die Besuche in der History die Kennung „von einer Erweiterung“
// (FROM_API) – 30 % aller Aufrufe des Rausch-Profils, im echten Profil 0 % (P3, 08.12.2026).
// Park-Seiten navigieren selbst (park.js); Rückfall tabs.update, wo kein Skript läuft
// (Fehlerseiten, PDF-Betrachter, about:blank). Liefert, ob der Rückfall nötig war.
// fresh (Einstieg, Suche): ohne Referrer. Sonst trüge Brave die vorige Seite als Herkunft ein, als
// hätte sie einen Link dorthin, und der neuen Website ginge sie als Referrer zu (12.12.2026).
async function go(tabId, url, fresh = false) {
  const t = await chrome.tabs.get(tabId);
  const cur = t.pendingUrl || t.url || "";
  try {
    if (isPark(cur)) {
      const r = await chrome.runtime.sendMessage({ go: url, tabId });
      if (r && r.ok) return false;
    } else if (/^https?:/.test(cur)) {
      const [res] = await chrome.scripting.executeScript({ target: { tabId }, func: pageGo, args: [url, fresh], injectImmediately: true });
      if (res && res.result) return false;
    }
  } catch (_) {}
  await chrome.tabs.update(tabId, { url });
  return true;
}

function pageGo(u, fresh) {
  if (!fresh || !document.body) { location.assign(u); return true; }
  // Unsichtbarer Link; den Klick sieht die Seite nicht (bubbles: false, wie pageClickNew).
  const a = document.createElement("a");
  a.href = u;
  a.rel = "noreferrer";
  a.style.cssText = "position:absolute;left:-9999px";
  document.body.appendChild(a);
  a.dispatchEvent(new MouseEvent("click", { bubbles: false, cancelable: true, view: window, button: 0 }));
  a.remove();
  return true;
}

// purgeParks entfernt die eigenen Seiten (park.html) aus der History: Jede Rauschsitzung wäre
// daran eindeutig zu erkennen (52 Einträge im Rausch-Profil, P3).
async function purgeParks() {
  if (!chrome.history) return 0;
  const origin = chrome.runtime.getURL("");
  const seen = new Set();
  for (const text of [chrome.runtime.id, "Reading Helper", "park.html"]) {
    const items = await chrome.history.search({ text, startTime: 0, maxResults: 5000 });
    for (const it of items) if (it.url && it.url.startsWith(origin)) seen.add(it.url);
  }
  for (const url of seen) await chrome.history.deleteUrl({ url });
  return seen.size;
}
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
  sendHello();
}

// Anmeldung beim Daemon. Mehrere Rausch-Profile haben dieselbe Erweiterung: sias nimmt nur die
// an, in deren Profil die Park-Seite seiner Sitzung offen ist (parks), und erkennt sie nach einem
// Neuladen an der Profil-Kennung (token, zufällig, bleibt im Profil gespeichert).
async function sendHello() {
  let token = "";
  try {
    const r = await chrome.storage.local.get("token");
    token = r.token;
    if (!token) {
      token = crypto.randomUUID();
      await chrome.storage.local.set({ token });
    }
  } catch (_) {}
  let parks = [];
  try {
    const tabs = await chrome.tabs.query({});
    parks = tabs.map((t) => t.pendingUrl || t.url || "").filter(isPark).map(launchTime).filter((t) => t > 0);
  } catch (_) {}
  send({ event: "hello", version: chrome.runtime.getManifest().version, build: BUILD, token, parks });
}

function send(msg) {
  if (port) port.postMessage(msg);
}

async function closeOwned() {
  for (const id of [...owned]) await closeWindow(id);
  await closeRemembered();
  await clearGuards();
}

// closeWindow schließt ein Rausch-Fenster samt Hintergrund-Tabs (F-N4). Erst die übrigen Tabs
// einzeln, dann das Fenster; danach wird geprüft, ob es wirklich weg ist.
async function closeWindow(wid) {
  for (const t of [...(ownedTabs.get(wid) || [])]) await clearGuard(t);
  owned.delete(wid);
  ownedTabs.delete(wid);
  allowOf.delete(wid);
  await rememberOwned();
  try {
    const tabs = await chrome.tabs.query({ windowId: wid });
    if (tabs.length > 1) await chrome.tabs.remove(tabs.slice(1).map((t) => t.id));
  } catch (_) {}
  for (let i = 0; i < 3; i++) {
    try { await chrome.windows.remove(wid); } catch (_) {}
    try { await chrome.windows.get(wid); } catch (_) { return true; } // weg
    await new Promise((r) => setTimeout(r, 300));
  }
  return false;
}

// Rausch-Fenster werden zusätzlich gespeichert (Fenster-ID → Tab-IDs): Startet der Service-Worker
// neu oder wird die Erweiterung neu geladen, sind owned/ownedTabs leer – ohne Gedächtnis bliebe
// das Fenster beim Abbruch stehen. Geschlossen wird ein gemerktes Fenster nur, wenn es nur noch
// gemerkte Tabs enthält (Fenster-IDs beginnen nach einem Brave-Neustart von vorn).
async function rememberOwned() {
  const list = [...ownedTabs.entries()].map(([wid, set]) => [wid, [...set]]);
  try { await chrome.storage.local.set({ ownedWins: list }); } catch (_) {}
}
async function closeRemembered() {
  let n = 0;
  let list = [];
  try { list = (await chrome.storage.local.get("ownedWins")).ownedWins || []; } catch (_) {}
  for (const [wid, entry] of list) {
    if (owned.has(wid)) continue;
    const tids = new Set(Array.isArray(entry) ? entry : [entry]); // Build ≤ 22: eine Tab-ID
    try {
      const w = await chrome.windows.get(wid, { populate: true });
      const tabs = w.tabs || [];
      if (tabs.length > 0 && tabs.every((t) => tids.has(t.id))) {
        for (const t of tabs) await clearGuard(t.id);
        await chrome.windows.remove(wid);
        n++;
      }
    } catch (_) {}
  }
  await rememberOwned();
  return n;
}

// --- Positivliste (Safety-Filter, F-X5) ---
// Für den Tab, den sias steuert, blockiert Brave jede Hauptseiten-Anfrage an Hosts außerhalb der
// Positivliste – auch Weiterleitungen –, bevor sie gesendet wird. Die Regeln gelten nur für
// diesen Tab (Session-Regeln mit tabIds), Tabs des Nutzers sind nie betroffen.
// Regeln eines Tabs erkennt die Erweiterung an ihrer Bedingung (tabIds), nicht an der ID: Tab-IDs
// können so groß sein, dass daraus abgeleitete Regel-IDs keine 32-Bit-Zahl mehr sind.
async function guardIdsOf(tabId) {
  const rules = await chrome.declarativeNetRequest.getSessionRules();
  return {
    mine: rules.filter((r) => (r.condition.tabIds || []).includes(tabId)).map((r) => r.id),
    next: rules.reduce((m, r) => Math.max(m, r.id), 0) + 1,
  };
}
async function setGuard(tabId, allow) {
  const { mine, next } = await guardIdsOf(tabId);
  await chrome.declarativeNetRequest.updateSessionRules({
    removeRuleIds: mine,
    addRules: [
      { id: next, priority: 1, action: { type: "block" }, condition: { resourceTypes: ["main_frame"], tabIds: [tabId] } },
      { id: next + 1, priority: 2, action: { type: "allow" }, condition: { resourceTypes: ["main_frame"], tabIds: [tabId], requestDomains: allow } },
    ],
  });
}
async function clearGuard(tabId) {
  try {
    const { mine } = await guardIdsOf(tabId);
    if (mine.length) await chrome.declarativeNetRequest.updateSessionRules({ removeRuleIds: mine });
  } catch (_) {}
}
async function clearGuards() {
  try {
    const rules = await chrome.declarativeNetRequest.getSessionRules();
    if (rules.length) await chrome.declarativeNetRequest.updateSessionRules({ removeRuleIds: rules.map((x) => x.id) });
  } catch (_) {}
}

// --- Neuer Tab wie Strg+Klick (P4) ---
// Eine Erweiterung kann ohne Nutzergeste keinen Tab öffnen, der in der History wie ein Klick in
// einen neuen Tab aussieht (Opener, Referrer): chrome.tabs.create/update tragen die Kennung „von
// einer Erweiterung“, window.open und target=_blank blockiert der Popup-Blocker. Deshalb erlaubt
// clickNew Popups für genau die aktuelle Seite für höchstens 3 s und klickt den Link mit
// target=_blank. Solange gilt die Positivliste für das ganze Rausch-Profil, nicht nur für den
// Tab – auch für Popups, die die Seite im selben Moment selbst öffnet.
let expectNew = null;
async function globalGuard(allow) {
  const rules = await chrome.declarativeNetRequest.getSessionRules();
  const next = rules.reduce((m, r) => Math.max(m, r.id), 0) + 1;
  await chrome.declarativeNetRequest.updateSessionRules({
    addRules: [
      { id: next, priority: 1, action: { type: "block" }, condition: { resourceTypes: ["main_frame"] } },
      { id: next + 1, priority: 2, action: { type: "allow" }, condition: { resourceTypes: ["main_frame"], requestDomains: allow } },
    ],
  });
  return [next, next + 1];
}
function pageClickNew(href, create) {
  let a;
  if (create) {
    a = document.createElement("a");
    a.href = href;
    a.style.cssText = "position:absolute;left:-9999px";
    document.body.appendChild(a);
  } else {
    const deepLinks = (root, acc = [], depth = 0) => {
      acc.push(...root.querySelectorAll("a[href]"));
      if (depth < 8) for (const e of root.querySelectorAll("*")) if (e.shadowRoot) deepLinks(e.shadowRoot, acc, depth + 1);
      return acc;
    };
    const all = deepLinks(document).filter((x) => x.href === href);
    const shown = (x) => { const r = x.getBoundingClientRect(); return r.width >= 2 && r.height >= 2; };
    a = all.find(shown) || all[0];
    if (!a) return false;
    a.scrollIntoView({ block: "center", behavior: "smooth" });
  }
  // Strg+Klick wie ein Mensch, der einen Link im neuen Tab öffnet: Nur so leitet der Browser den
  // Link selbst in einen neuen Tab um und trägt in der History den Opener ein. target=_blank
  // oder window.open legt die Seite ein Popup an – ohne Opener (Test 11.12.2026).
  // Den selbst angelegten Link (Einstieg, Suche) sieht die Seite nicht: Spiele und Single-Page-Apps
  // fangen Klicks auf Dokumentebene ab (11.12.2026: diep.io, lichess.org).
  const ev = new MouseEvent("click", { bubbles: !create, cancelable: true, view: window, ctrlKey: true, button: 0 });
  setTimeout(() => { a.dispatchEvent(ev); if (create) a.remove(); }, create ? 50 : 400 + Math.random() * 600);
  return true;
}
async function clickNew(tabId, href, create) {
  const src = await chrome.tabs.get(tabId);
  const wid = src.windowId;
  if (!owned.has(wid) || !isOwnTab(wid, tabId)) throw new Error("Tab gehört nicht sias");
  const allow = allowOf.get(wid);
  if (!allow) throw new Error("keine Positivliste für dieses Fenster");
  if (!chrome.contentSettings) throw new Error("contentSettings fehlt");
  const u = new URL(src.url);
  if (!/^https?:$/.test(u.protocol)) throw new Error("keine Webseite");
  const pattern = u.protocol + "//" + u.hostname + "/*";
  // Normalisiert vergleichen: „https://host“ und „https://host/“ sind dieselbe Adresse
  // (11.12.2026: der richtige Tab wurde als fremdes Popup geschlossen).
  const strip = (x) => { try { return new URL(x).href.split("#")[0]; } catch (_) { return (x || "").split("#")[0]; } };
  const ruleIds = await globalGuard(allow);
  let got = null;
  const done = new Promise((resolve) => {
    expectNew = {
      src: tabId, wid,
      onTab: async (t) => {
        const tu = t.pendingUrl || t.url || "";
        if (!got && t.windowId === wid && (tu === "" || tu === "about:blank" || strip(tu) === strip(href))) {
          got = t;
          ownTab(wid, t.id);
          rememberOwned();
          await setGuard(t.id, allow);
          resolve();
        } else {
          try { await chrome.tabs.remove(t.id); } catch (_) {}
        }
      },
    };
    setTimeout(resolve, 3000);
  });
  try {
    await chrome.contentSettings.popups.set({ primaryPattern: pattern, setting: "allow" });
    const ok = await inPage(tabId, pageClickNew, [href, !!create]);
    if (ok) await done;
  } finally {
    expectNew = null;
    try { await chrome.contentSettings.popups.clear({}); } catch (_) {}
    try { await chrome.declarativeNetRequest.updateSessionRules({ removeRuleIds: ruleIds }); } catch (_) {}
  }
  if (got) {
    try { await chrome.tabs.update(got.id, { muted: true }); } catch (_) {}
  }
  return got ? got.id : null;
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
  // sias startet (auch als Tab in offenem Fenster): verbinden bzw. neu anmelden, damit sias
  // die Park-Seite diesem Profil zuordnen kann.
  if (isPark(tab.pendingUrl || tab.url)) { if (port) sendHello(); else connect(); }
  const wid = tab.windowId;
  // Erwarteter neuer Tab aus clickNew (Link mit target=_blank): übernehmen; andere Tabs, die die
  // Seite im selben Moment öffnet (Werbe-Popups), sofort schließen.
  if (expectNew && (tab.openerTabId === expectNew.src || wid === expectNew.wid)) {
    expectNew.onTab(tab);
    return;
  }
  if (!owned.has(wid) || isOwnTab(wid, tab.id)) return;
  // Eigener Hintergrund-Tab, der gerade entsteht (onCreated kommt vor dem Ergebnis von
  // chrome.tabs.create): nur leere Seiten, die Zieladresse setzt openBg erst nach der Regel.
  const u = tab.pendingUrl || tab.url || "";
  if (creating > 0 && (u === "" || u === "about:blank")) { creating--; ownTab(wid, tab.id); rememberOwned(); return; }
  const ours = [...(ownedTabs.get(wid) || [])];
  owned.delete(wid);
  ownedTabs.delete(wid);
  allowOf.delete(wid);
  rememberOwned();
  for (const t of ours) {
    await clearGuard(t);
    try { await chrome.tabs.remove(t); } catch (_) {}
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
chrome.windows.onRemoved.addListener((id) => {
  for (const t of ownedTabs.get(id) || []) clearGuard(t);
  if (ownedTabs.has(id)) { owned.delete(id); ownedTabs.delete(id); allowOf.delete(id); rememberOwned(); }
  owned.delete(id); markLaunch(id, false);
});
chrome.tabs.onRemoved.addListener((tid, info) => {
  const set = ownedTabs.get(info.windowId);
  if (set && set.delete(tid)) { clearGuard(tid); rememberOwned(); send({ event: "tabGone", tabId: tid, windowClosing: info.isWindowClosing }); }
});
// Brave tauscht den Inhalt eines Tabs manchmal aus (Vorladen) – dann ändert sich die Tab-ID.
chrome.tabs.onReplaced.addListener((added, removed) => {
  for (const [wid, set] of ownedTabs) {
    if (set.delete(removed)) { set.add(added); clearGuard(removed); const a = allowOf.get(wid); if (a) setGuard(added, a); rememberOwned(); }
  }
  send({ event: "tabReplaced", added, removed });
});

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

// waitStart: true, sobald der Tab zu laden beginnt oder eine andere Adresse als before zeigt
// (bfcache lädt ohne „loading“); false nach timeoutMs.
function waitStart(tabId, before, timeoutMs) {
  return new Promise((resolve) => {
    const listener = (id, info, tab) => {
      if (id !== tabId) return;
      if (info.status === "loading" || (tab && tab.url && tab.url !== before)) finish(true);
    };
    const timer = setTimeout(() => finish(false), timeoutMs);
    let done = false;
    function finish(ok) {
      if (done) return;
      done = true;
      chrome.tabs.onUpdated.removeListener(listener);
      clearTimeout(timer);
      resolve(ok);
    }
    chrome.tabs.onUpdated.addListener(listener);
  });
}

// --- Seitenfunktionen (laufen im Kontext der Seite) ---

function pageLinks() {
  const out = [];
  const seen = new Set();
  // Links auch in offenen Shadow Roots (Web-Komponenten, z. B. archive.org).
  const deepLinks = (root, acc = [], depth = 0) => {
    acc.push(...root.querySelectorAll("a[href]"));
    if (depth < 8) for (const e of root.querySelectorAll("*")) if (e.shadowRoot) deepLinks(e.shadowRoot, acc, depth + 1);
    return acc;
  };
  for (const a of deepLinks(document)) {
    const href = a.href;
    if (!href.startsWith("http") || seen.has(href)) continue;
    const r = a.getBoundingClientRect();
    const st = getComputedStyle(a);
    if (r.width < 2 || r.height < 2 || st.visibility === "hidden" || st.display === "none") continue;
    seen.add(href);
    // Fußzeile und Menüs: Dort klickt beim Stöbern kaum jemand.
    const ort = a.closest('footer, [role="contentinfo"], #footer, .footer, #navFooter') ? "fuss"
      : a.closest('nav, header, [role="navigation"], [role="banner"]') && !a.closest("article, main") ? "nav" : "";
    out.push({ href, text: (a.innerText || a.title || "").trim().slice(0, 120), rel: a.rel || "", ort });
    if (out.length >= 400) break;
  }
  const h1 = document.querySelector("h1");
  // <link rel="next"> im Kopf: nur Hinweis, welcher sichtbare Link „nächste Seite“ ist.
  const nextHead = document.querySelector('link[rel~="next" i][href]');
  const rating = document.querySelector('meta[name="rating" i]');
  // Spielfläche (F-N7): großes sichtbares Canvas oder großes iframe, das kein Video-Player und
  // keine Werbung ist.
  const big = (el, w, h) => {
    const r = el.getBoundingClientRect();
    return r.width >= w && r.height >= h && r.bottom > 0 && r.top < innerHeight;
  };
  const noGame = /youtube|youtu\.be|vimeo|dailymotion|twitch|doubleclick|googlesyndication|adservice|amazon-adsystem|disqus|recaptcha|turnstile|captcha|consent|privacy|cmp|sourcepoint|didomi|usercentrics|onetrust|cookiebot|trustarc|quantcast|contentpass/i;
  const game = [...document.querySelectorAll("canvas")].some((c) => big(c, 400, 300)) ||
    [...document.querySelectorAll("iframe")].some((f) => big(f, 480, 320) && /^https?:/.test(f.src || "") && !noGame.test(f.src));
  // Captcha im iframe über der Seite (DataDome, hCaptcha, Cloudflare, reCAPTCHA, Arkose, PerimeterX).
  const challengeRe = /captcha-delivery\.com|captcha|challenges\.cloudflare\.com|hcaptcha|arkoselabs|funcaptcha|perimeterx|px-cloud|px-cdn/i;
  const challenge = [...document.querySelectorAll("iframe")].some((f) => big(f, 300, 200) && challengeRe.test(f.src || ""));
  // Sperrseite (Bot-/IP-Sperre, 7.4): kurzer Seitentext mit typischer Meldung.
  let blockpage = "";
  const body = document.body ? document.body.innerText : "";
  if (body.length < 4000) {
    const m = body.match(/blocked by network security|you(?:'|’)ve been blocked|you have been blocked|sorry, you have been blocked|access denied|request (?:has been )?blocked|error 1020|not authorized to view this page|zugriff verweigert|ihre anfrage wurde blockiert/i);
    if (m) blockpage = m[0];
    // Fehlerseite ohne jeden Link, die nur im Titel als solche erkennbar ist (eBay, 12.12.2026).
    else if (out.length === 0 && /^(error page|error \d{3}|fehlerseite|pardon our interruption)\b/i.test(document.title.trim())) blockpage = document.title.trim().slice(0, 60);
  }
  // Bot-Prüfung über dem Inhalt (YouTube-Videoseite ohne Anmeldung, 07.12.2026): steht ganz oben,
  // die Seite darunter ist lang.
  const bot = body.slice(0, 600).match(/confirm you(?:'|’)re not a bot|bestätigen, dass du kein bot bist|verify you(?:'|’)re not a bot/i);
  if (bot) blockpage = bot[0];
  return {
    blockpage, challenge,
    url: location.href, title: document.title, h1: h1 ? h1.innerText.trim().slice(0, 200) : "",
    rating: rating ? rating.content : "", links: out, next: nextHead ? nextHead.href : "", lang: document.documentElement.lang || "",
    visibility: document.visibilityState, focus: document.hasFocus(), game,
    doc: performance.timeOrigin, // gleiches Dokument = nur neue Ansicht (Web-App), nicht neu geladen
  };
}

// Tippt eine Suchanfrage nach Plan (Go: internal/typing) ins Suchfeld. Jedes Zeichen löst
// keydown/input/keyup aus, damit die Suchmaschine Vorschläge abruft. Absenden nur über ein
// GET-Formular desselben Hosts (Suchformular); sonst übernimmt sias die Navigation.
// site: Suchfeld einer gewöhnlichen Seite (YouTube, Wikipedia, Foren, Bibliotheken). Dann nur
// ein reines Suchformular: GET, derselbe Host, höchstens 5 Felder, kein Passwort-, E-Mail- oder
// Datei-Feld – alles andere wird nicht angefasst (F-N9).
async function pageType(keys, submit, site) {
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  let sel = 'textarea[name="q"], input[name="q"], input[type="search"], input[name="query"]';
  if (site) sel += ', input[name="search_query"], input[name="search"], input[name="s"], input[name="keywords"]';
  const searchForm = (f) => {
    if (!f) return true; // Feld ohne Formular: Suche per Skript der Seite
    if (f.querySelector('input[type="password"], input[type="email"], input[type="file"]')) return false;
    return [...f.elements].filter((e) => e.name).length <= 5;
  };
  const el = [...document.querySelectorAll(sel)].find((e) => {
    const r = e.getBoundingClientRect();
    return r.width > 20 && r.height > 8 && !e.disabled && !e.readOnly && (!site || searchForm(e.form));
  });
  if (!el) return { found: false };
  el.scrollIntoView({ block: "center" });
  for (const t of ["pointerdown", "mousedown", "pointerup", "mouseup", "click"]) el.dispatchEvent(new MouseEvent(t, { bubbles: true, cancelable: true }));
  el.focus();
  el.dispatchEvent(new FocusEvent("focusin", { bubbles: true }));
  const proto = el.tagName === "TEXTAREA" ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
  const setValue = Object.getOwnPropertyDescriptor(proto, "value").set;
  if (el.value) {
    setValue.call(el, "");
    el.dispatchEvent(new InputEvent("input", { bubbles: true, inputType: "deleteContentBackward" }));
  }
  performance.clearResourceTimings(); // Puffer fasst nur 250 Einträge
  for (const k of keys) {
    await sleep(k.d);
    const bs = k.k === "\b";
    const key = bs ? "Backspace" : k.k;
    el.dispatchEvent(new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true }));
    if (!bs) el.dispatchEvent(new KeyboardEvent("keypress", { key, bubbles: true, cancelable: true }));
    const inputType = bs ? "deleteContentBackward" : "insertText";
    el.dispatchEvent(new InputEvent("beforeinput", { bubbles: true, cancelable: true, inputType, data: bs ? null : k.k }));
    setValue.call(el, bs ? el.value.slice(0, -1) : el.value + k.k);
    el.dispatchEvent(new InputEvent("input", { bubbles: true, inputType, data: bs ? null : k.k }));
    el.dispatchEvent(new KeyboardEvent("keyup", { key, bubbles: true, cancelable: true }));
  }
  const suggest = performance.getEntriesByType("resource")
    .filter((e) => /suggest|complete|autocomplete|[/]ac[/?]/i.test(e.name)).length;
  let submitted = false;
  if (submit) {
    await sleep(300 + Math.random() * 900);
    const f = el.form;
    let sameHost = false;
    try { sameHost = !!f && new URL(f.action || location.href).host === location.host; } catch (_) {}
    if (f && (f.method || "get").toLowerCase() === "get" && sameHost) {
      setTimeout(() => f.requestSubmit(), 30);
      submitted = true;
    }
  }
  return { found: true, value: el.value, suggest, submitted };
}

// Cookie-Banner (Pflichtenheft 7.4, F-N9): Knopf mit genau passender Beschriftung klicken –
// „Alle ablehnen“ bzw. „Alle akzeptieren“ je nach Persona. Nur Knöpfe, deren ganzer Text einer
// der Formulierungen entspricht; sonst nichts. Läuft in allen Frames (Banner oft im iframe).
function pageConsent(mode) {
  const reject = ["reject all", "alle ablehnen", "ablehnen", "reject", "decline", "decline all",
    "nur notwendige", "nur notwendige cookies", "only necessary", "necessary only", "use necessary cookies only",
    "nur erforderliche", "nur erforderliche cookies", "رفض الكل", "رفض"];
  const accept = ["accept all", "alle akzeptieren", "akzeptieren", "accept", "accept all cookies",
    "accept cookies", "cookies akzeptieren", "zustimmen", "alle zustimmen", "zustimmen und weiter",
    "akzeptieren und weiter", "agree", "i agree", "einverstanden",
    "alle zulassen", "alle annehmen", "alle cookies akzeptieren", "قبول الكل", "قبول"];
  const want = mode === "akzeptieren" ? accept : reject;
  const norm = (s) => (s || "").replace(/\s+/g, " ").trim().toLowerCase();
  // Nur mit Cookie-Bezug im Umfeld des Knopfs, nie bei Altersabfragen (F-X1c: nicht umgehen).
  const cookieRe = /cookie|consent|datenschutz|privacy|tracking|ملفات تعريف الارتباط|الكوكيز/i;
  const ageRe = /18\+|\b18 (years|jahre)|volljährig|age verification|altersverifikation|altersprüfung|alter bestätigen|confirm your age|are you (18|over)|adult content|erwachsene/i;
  const context = (e) => {
    for (let n = e.parentElement, i = 0; n && i < 8; n = n.parentElement, i++) {
      const t = n.innerText || "";
      if (t.length > 4000) break;
      if (cookieRe.test(t)) return t;
    }
    return "";
  };
  const shown = (e) => {
    const r = e.getBoundingClientRect();
    const st = getComputedStyle(e);
    return r.width >= 8 && r.height >= 8 && st.visibility !== "hidden" && st.display !== "none";
  };
  if (ageRe.test((document.body && document.body.innerText || "").slice(0, 5000))) return { clicked: false, age: true };
  const cand = [...document.querySelectorAll('button, [role="button"], input[type="submit"], input[type="button"]')].filter(shown);
  for (const w of want) {
    const b = cand.find((e) => norm(e.innerText || e.value) === w || norm(e.getAttribute("aria-label")) === w);
    if (b) {
      const ctx = context(b);
      if (!ctx || ageRe.test(ctx)) continue;
      b.click();
      return { clicked: true, text: w };
    }
  }
  // „Zustimmen oder Abo“ (PUR, contentpass): kein Ablehnen, dafür ein Bezahlangebot, und die
  // Einwilligung ersetzt die Seite (kaum Links im Frame). Eine Persona, die ablehnt, verlässt die
  // Seite (Entscheidung 07.12.2026); nichts wird geklickt.
  if (mode !== "akzeptieren" && document.querySelectorAll("a[href]").length < 25) {
    const payRe = /\bpur\b|pur-abo|contentpass|werbefrei|ohne werbung|ad-free|ad free|abo abschlie|jetzt abonnieren|subscribe/i;
    const consentRe = /zustimm|einwillig|consent|accept|akzeptier|agree|einverstanden/i;
    const offers = [...document.querySelectorAll('a, button, [role="button"]')].filter(shown).filter((e) => payRe.test(norm(e.innerText || e.value)));
    const page = (document.body && document.body.innerText) || "";
    if (page.length < 6000 && consentRe.test(page) && !ageRe.test(page)) {
      for (const o of offers) if (context(o)) return { clicked: false, payOrOk: true };
    }
  }
  return { clicked: false };
}

// Video (F-N6): das größte sichtbare Video der Seite. probe liest nur; play startet es stumm in
// der gewünschten Qualität (YouTube-Player-Schnittstelle, deshalb im Seitenkontext „MAIN“).
function pageVideo(action, quality) {
  const area = (v) => { const r = v.getBoundingClientRect(); return r.width * r.height; };
  const vs = [...document.querySelectorAll("video")].filter((v) => {
    const r = v.getBoundingClientRect();
    return r.width >= 320 && r.height >= 180;
  }).sort((a, b) => area(b) - area(a));
  const v = vs[0];
  if (!v) return { found: false };
  if (action === "play") {
    v.muted = true;
    const mp = document.getElementById("movie_player");
    if (mp && typeof mp.setPlaybackQualityRange === "function") {
      try { mp.setPlaybackQualityRange(quality, quality); } catch (_) {}
    }
    if (v.paused) v.play().catch(() => {});
  }
  if (action === "pause" && !v.paused) v.pause();
  // duration: 0 = noch nicht geladen (NaN), -1 = Livestream (Infinity)
  const d = v.duration;
  return { found: true, duration: Number.isNaN(d) ? 0 : Number.isFinite(d) ? d : -1, current: v.currentTime, paused: v.paused, ended: v.ended };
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

// pageMapPan: Karte (Google Maps) wie mit der Maus bewegen – ziehen oder mit dem Mausrad zoomen.
// Die Ereignisse gehen an das Element in der Mitte der Karte; Maps schreibt die neue Ansicht danach
// in die Adresse (in der History ein Besuch je Ansicht, wie beim Nutzer).
async function pageMapPan(kind) {
  const before = location.href;
  const cx = window.innerWidth * (0.45 + Math.random() * 0.25);
  const cy = window.innerHeight * (0.35 + Math.random() * 0.3);
  const el = document.elementFromPoint(cx, cy);
  if (!el) return { found: false };
  const wait = (ms) => new Promise((r) => setTimeout(r, ms));
  const opt = (x, y, buttons) => ({ bubbles: true, cancelable: true, composed: true, view: window, clientX: x, clientY: y, screenX: x, screenY: y, button: 0, buttons, pointerId: 1, pointerType: "mouse", isPrimary: true });
  if (kind === "zoom") {
    const dir = Math.random() < 0.65 ? -1 : 1; // meist hineinzoomen
    const n = 1 + Math.floor(Math.random() * 3);
    for (let i = 0; i < n; i++) {
      el.dispatchEvent(new WheelEvent("wheel", { ...opt(cx, cy, 0), deltaY: dir * 100, deltaMode: 0 }));
      await wait(120 + Math.random() * 200);
    }
  } else {
    const ang = Math.random() * 2 * Math.PI;
    const dist = 120 + Math.random() * 260;
    const dx = Math.cos(ang) * dist, dy = Math.sin(ang) * dist;
    el.dispatchEvent(new PointerEvent("pointerdown", opt(cx, cy, 1)));
    el.dispatchEvent(new MouseEvent("mousedown", opt(cx, cy, 1)));
    const steps = 8 + Math.floor(Math.random() * 10);
    for (let i = 1; i <= steps; i++) {
      const x = cx + (dx * i) / steps, y = cy + (dy * i) / steps;
      const t = document.elementFromPoint(x, y) || el;
      t.dispatchEvent(new PointerEvent("pointermove", opt(x, y, 1)));
      t.dispatchEvent(new MouseEvent("mousemove", opt(x, y, 1)));
      await wait(12 + Math.random() * 25);
    }
    const ex = cx + dx, ey = cy + dy;
    const t = document.elementFromPoint(ex, ey) || el;
    t.dispatchEvent(new PointerEvent("pointerup", opt(ex, ey, 0)));
    t.dispatchEvent(new MouseEvent("mouseup", opt(ex, ey, 0)));
  }
  await wait(1500);
  return { found: true, tag: el.tagName, moved: location.href !== before, url: location.href };
}

function pageClick(href) {
  // Sichtbare Treffer zuerst: dieselbe Adresse steht oft auch in versteckten Menüs/Karussells.
  // Links auch in offenen Shadow Roots (Web-Komponenten, z. B. archive.org).
  const deepLinks = (root, acc = [], depth = 0) => {
    acc.push(...root.querySelectorAll("a[href]"));
    if (depth < 8) for (const e of root.querySelectorAll("*")) if (e.shadowRoot) deepLinks(e.shadowRoot, acc, depth + 1);
    return acc;
  };
  const all = deepLinks(document).filter((a) => a.href === href);
  const shown = (a) => {
    const r = a.getBoundingClientRect();
    const st = getComputedStyle(a);
    return r.width >= 2 && r.height >= 2 && st.visibility !== "hidden" && st.display !== "none";
  };
  const a = all.find(shown) || all[0];
  if (!a) return false;
  a.scrollIntoView({ block: "center", behavior: "smooth" });
  a.removeAttribute("target"); // im selben Tab bleiben
  setTimeout(() => a.click(), 400 + Math.random() * 600);
  return true;
}

// now: sofort einspringen statt auf document_idle zu warten – Seiten, die lange nachladen,
// ließen „links“ sonst in die 20-s-Grenze laufen (kindergesundheit-info.de, u.ae; 07.12.2026).
async function inPage(tabId, func, args = [], world = "ISOLATED", now = false) {
  const [res] = await chrome.scripting.executeScript({ target: { tabId }, func, args, world, injectImmediately: now });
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
        ownTab(w.id, tab.id);
        await rememberOwned();
        if (msg.allow) { allowOf.set(w.id, msg.allow); await setGuard(tab.id, msg.allow); }
        await chrome.tabs.update(tab.id, { muted: true });
        await waitComplete(tab.id, 5000); // park.js muss lauschen
        await new Promise((r) => setTimeout(r, 400));
        const started = waitStart(tab.id, PARK, 4000);
        await go(tab.id, msg.url);
        await started;
        const loaded = await waitComplete(tab.id, msg.timeout || 30000);
        purgeParks().catch(() => {});
        return reply({ windowId: w.id, tabId: tab.id, loaded });
      }
      case "navigate": {
        const before = (await chrome.tabs.get(msg.tabId)).url;
        const started = waitStart(msg.tabId, before, 4000);
        let api = await go(msg.tabId, msg.url, !!msg.fresh);
        // Hat der unsichtbare Link nichts bewirkt, auf dem gewöhnlichen Weg.
        if (!(await started) && msg.fresh && !api) {
          const t = await chrome.tabs.get(msg.tabId);
          if (t.url === before && !t.pendingUrl && t.status === "complete") api = await go(msg.tabId, msg.url);
        }
        return reply({ api, loaded: await waitComplete(msg.tabId, msg.timeout || 30000) });
      }
      case "click": {
        // navigated: hat sich die Adresse geändert? Manche Seiten (Router, Overlays) schlucken den
        // Klick – dann ruft sias das Ziel direkt auf.
        const before = (await chrome.tabs.get(msg.tabId)).url || "";
        const clicked = await inPage(msg.tabId, pageClick, [msg.href]);
        if (!clicked) return reply({ clicked: false, navigated: false, loaded: false });
        let url = before;
        for (let i = 0; i < 28 && url === before; i++) {
          await new Promise((r) => setTimeout(r, 250));
          const t = await chrome.tabs.get(msg.tabId);
          url = t.pendingUrl || t.url || "";
        }
        const strip = (u) => u.split("#")[0];
        const navigated = strip(url) !== strip(before);
        const loaded = navigated ? await waitComplete(msg.tabId, msg.timeout || 30000) : false;
        return reply({ clicked: true, navigated, loaded, url });
      }
      case "openBg": {
        // Link im Hintergrund-Tab öffnen (F-N4), wie Strg+Klick: neben dem Tab, nicht aktiv.
        // Erst leer anlegen, dann die Positivliste für den neuen Tab, erst dann die Adresse –
        // so geht keine Anfrage an der Regel vorbei.
        const src = await chrome.tabs.get(msg.tabId);
        const wid = src.windowId;
        if (!owned.has(wid) || !isOwnTab(wid, msg.tabId)) return fail("Tab gehört nicht sias");
        const allow = allowOf.get(wid);
        if (!allow) return fail("keine Positivliste für dieses Fenster");
        const before = new Set(ownedTabs.get(wid) || []);
        creating++;
        let t;
        try {
          t = await chrome.tabs.create({ windowId: wid, url: "about:blank", active: false, index: src.index + 1, openerTabId: msg.tabId });
        } finally {
          creating = 0;
        }
        ownTab(wid, t.id);
        // Hat zufällig im selben Moment eine Seite einen leeren Tab geöffnet, wurde er oben für
        // unseren gehalten: er hat keine Regel und wird sofort geschlossen.
        for (const x of [...(ownedTabs.get(wid) || [])]) {
          if (x !== t.id && !before.has(x)) {
            ownedTabs.get(wid).delete(x);
            try { await chrome.tabs.remove(x); } catch (_) {}
          }
        }
        await rememberOwned();
        await setGuard(t.id, allow);
        await chrome.tabs.update(t.id, { muted: true });
        await go(t.id, msg.url);
        return reply({ tabId: t.id });
      }
      case "clickNew": {
        const id = await clickNew(msg.tabId, msg.href, msg.create);
        let info = {};
        if (id != null) { try { const t = await chrome.tabs.get(id); info = { windowId: t.windowId, srcWindow: (await chrome.tabs.get(msg.tabId)).windowId, url: t.pendingUrl || t.url || "" }; } catch (e) { info = { gone: String(e) }; } }
        return reply({ tabId: id, info });
      }
      case "switchTab": {
        const t = await chrome.tabs.get(msg.tabId);
        if (!isOwnTab(t.windowId, t.id)) return fail("Tab gehört nicht sias");
        await chrome.tabs.update(t.id, { active: true });
        return reply({ loaded: await waitComplete(t.id, msg.timeout || 15000), url: t.url || "" });
      }
      case "closeTab": {
        const t = await chrome.tabs.get(msg.tabId);
        if (!isOwnTab(t.windowId, t.id)) return fail("Tab gehört nicht sias");
        if ((ownedTabs.get(t.windowId) || new Set()).size <= 1) return fail("letzter Tab");
        await clearGuard(t.id);
        await chrome.tabs.remove(t.id);
        return reply({});
      }
      case "reloadTab":
        await chrome.tabs.reload(msg.tabId);
        return reply({ loaded: await waitComplete(msg.tabId, msg.timeout || 30000) });
      case "links":
        return reply(await inPage(msg.tabId, pageLinks, [], "ISOLATED", true));
      case "consent": {
        const rs = await chrome.scripting.executeScript({ target: { tabId: msg.tabId, allFrames: true }, func: pageConsent, args: [msg.mode || "ablehnen"] });
        const hit = rs.map((r) => r && r.result).find((r) => r && r.clicked);
        if (!hit) return reply({ clicked: false, payOrOk: rs.some((r) => r && r.result && r.result.payOrOk) });
        await new Promise((r) => setTimeout(r, 1500));
        return reply({ clicked: true, text: hit.text, loaded: await waitComplete(msg.tabId, 15000) });
      }
      case "video":
        return reply(await inPage(msg.tabId, pageVideo, [msg.action || "probe", msg.quality || "large"], "MAIN"));
      case "type": {
        const r = await inPage(msg.tabId, pageType, [msg.keys || [], !!msg.submit, !!msg.site]);
        if (!r || !r.submitted) return reply(r || { found: false });
        await new Promise((res) => setTimeout(res, 800));
        return reply({ ...r, loaded: await waitComplete(msg.tabId, msg.timeout || 30000) });
      }
      case "mapPan":
        return reply(await inPage(msg.tabId, pageMapPan, [msg.kind || "drag"]));
      case "scroll":
        return reply(await inPage(msg.tabId, pageScroll, [msg.steps || 5, msg.minDelay || 800, msg.maxDelay || 3000]));
      case "back": {
        // Erst den Wechsel abwarten: direkt nach goBack meldet der Tab noch „complete“ für die
        // alte Seite (LinkedIn, 07.12.2026: „zurück“ blieb scheinbar auf derselben Seite).
        const before = (await chrome.tabs.get(msg.tabId)).url;
        const started = waitStart(msg.tabId, before, 4000);
        await chrome.tabs.goBack(msg.tabId);
        const moved = await started;
        return reply({ moved, loaded: await waitComplete(msg.tabId, msg.timeout || 30000) });
      }
      case "closeOthers": {
        // Schließt nur, was sias selbst geöffnet hat: Park-Seiten, gestartet ab msg.since
        // (Startzeitpunkt der Sitzung), und gemerkte Startfenster. Besteht ein Fenster nur
        // daraus, wird es ganz geschlossen, sonst nur die Park-Tabs. Fenster und Tabs des
        // Nutzers bleiben unangetastet. msg.orphans: zusätzlich Fenster, die nur leere neue Tabs
        // oder Park-Seiten enthalten – Reste früherer Sitzungen (das Profil gehört sias allein).
        const ws = await chrome.windows.getAll({ populate: true });
        const empty = (u) => isPark(u) || u === "" || u === "about:blank" || /^(chrome|brave):\/\/newtab\/?$/.test(u);
        const launch = await launchWindows();
        const mine = (u) => isPark(u) && (msg.since ? launchTime(u) >= msg.since : freshLaunch(u));
        let n = msg.orphans ? await closeRemembered() : 0;
        for (const w of ws) {
          if (owned.has(w.id)) continue;
          const tabs = w.tabs || [];
          const parks = tabs.filter((t) => mine(t.pendingUrl || t.url || ""));
          const orphan = msg.orphans && tabs.length > 0 && tabs.every((t) => empty(t.pendingUrl || t.url || ""));
          if (launch.has(w.id) || orphan || (tabs.length > 0 && parks.length === tabs.length)) {
            try { await chrome.windows.remove(w.id); n++; } catch (_) {}
          } else if (parks.length > 0) {
            try { await chrome.tabs.remove(parks.map((t) => t.id)); n++; } catch (_) {}
          }
        }
        return reply({ closed: n });
      }
      case "close":
        if (owned.has(msg.windowId)) return reply({ closed: await closeWindow(msg.windowId) });
        return reply({ closed: false });
      case "reload":
        // Neuen Code der Erweiterung von der Platte laden (nach Updates).
        reply({});
        setTimeout(() => chrome.runtime.reload(), 100);
        return;
      case "closeAll":
        await closeOwned();
        return reply({});
      case "windows": {
        const ws = await chrome.windows.getAll({ populate: true });
        const launch = await launchWindows();
        return reply({ windows: ws.map((w) => ({
          id: w.id, owned: owned.has(w.id), launch: launch.has(w.id),
          tabs: (w.tabs || []).map((t) => ({ url: t.pendingUrl || t.url || "", title: t.title || "" })),
        })) });
      }
      default:
        return fail("unbekannter Befehl " + msg.cmd);
    }
  } catch (e) {
    fail(e);
  }
}

clearGuards(); // Reste nach Absturz des Service-Workers
connect();
