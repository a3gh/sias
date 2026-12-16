// Extension in the noise profile (stage S2). It exclusively runs commands of the helper daemon,
// which it reaches via native messaging. Without a daemon it does nothing.
//
// Safety rule (kill switch): if the connection to the daemon breaks, the extension closes
// all windows it opened at once and makes no further request.

const HOST = "local.reading.helper";
const BUILD = 41; // increase on every change; the daemon reloads the extension on a mismatch

const PARK = chrome.runtime.getURL("park.html");

let port = null;
const owned = new Set(); // window IDs this extension opened
const ownedTabs = new Map(); // window ID → set of the tabs the extension created in it (F-N4)
const allowOf = new Map(); // window ID → allow list, applies to every tab of the window
let creating = 0; // own tabs currently being created (before onCreated, see guard 2)
const ownTab = (wid, tid) => { if (!ownedTabs.has(wid)) ownedTabs.set(wid, new Set()); ownedTabs.get(wid).add(tid); };
const isOwnTab = (wid, tid) => ownedTabs.has(wid) && ownedTabs.get(wid).has(tid);

const isPark = (u) => !!u && u.startsWith(PARK);

// go navigates tabId to url like a click in the page context (location.assign). Via
// chrome.tabs.update the visits would carry the mark "from an extension" in the history
// (FROM_API) – 30 % of all visits of the noise profile, 0 % in the real profile (P3, 08.12.2026).
// Park pages navigate by themselves (park.js); fallback tabs.update where no script runs
// (error pages, PDF viewer, about:blank). Returns whether the fallback was needed.
// fresh (entry, search): without referrer. Otherwise Brave would record the previous page as origin,
// as if it had a link there, and it would reach the new site as referrer (12.12.2026).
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
  // Invisible link; the page does not see the click (bubbles: false, like pageClickNew).
  const a = document.createElement("a");
  a.href = u;
  a.rel = "noreferrer";
  a.style.cssText = "position:absolute;left:-9999px";
  document.body.appendChild(a);
  a.dispatchEvent(new MouseEvent("click", { bubbles: false, cancelable: true, view: window, button: 0 }));
  a.remove();
  return true;
}

// purgeParks removes the own pages (park.html) from the history: every noise session would
// be unambiguously recognisable by them (52 entries in the noise profile, P3).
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
// The daemon starts the profile with park.html?t=<timestamp>. Older park pages come from a
// restored session and belong to the user.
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

// Sign-on with the daemon. Several noise profiles have the same extension: the daemon only accepts
// the one in whose profile its session's park page is open (parks), and recognises it after a
// reload by the profile token (token, random, stays stored in the profile).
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

// closeWindow closes a noise window including background tabs (F-N4). First the other tabs
// one by one, then the window; afterwards it checks whether it is really gone.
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
    try { await chrome.windows.get(wid); } catch (_) { return true; } // gone
    await new Promise((r) => setTimeout(r, 300));
  }
  return false;
}

// Noise windows are also stored (window ID → tab IDs): if the service worker restarts
// or the extension is reloaded, owned/ownedTabs are empty – without memory the window would
// stay behind on an abort. A remembered window is only closed if it contains nothing but
// remembered tabs (window IDs start over after a Brave restart).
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
    const tids = new Set(Array.isArray(entry) ? entry : [entry]); // build ≤ 22: one tab ID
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

// --- Allow list (safety filter, F-X5) ---
// For the tab the daemon controls, Brave blocks every main frame request to hosts outside the
// allow list – redirects included – before it is sent. The rules only apply to
// this tab (session rules with tabIds); the user's tabs are never affected.
// The extension recognises a tab's rules by their condition (tabIds), not by the ID: tab IDs
// can be so large that rule IDs derived from them are no longer 32-bit numbers.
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

// --- New tab like Ctrl+click (P4) ---
// Without a user gesture an extension cannot open a tab that looks like a click into a new tab
// in the history (opener, referrer): chrome.tabs.create/update carry the mark "from an
// extension", window.open and target=_blank are blocked by the popup blocker. So
// clickNew allows popups for exactly the current page for at most 3 s and clicks the link with
// target=_blank. Meanwhile the allow list applies to the whole noise profile, not only to the
// tab – also to popups the page opens itself at the same moment.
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
  // Ctrl+click like a human opening a link in a new tab: only then does the browser itself
  // redirect the link into a new tab and record the opener in the history. target=_blank
  // or window.open makes the page create a popup – without opener (test 11.12.2026).
  // The page does not see the link created by us (entry, search): games and single-page apps
  // catch clicks at document level (11.12.2026: diep.io, lichess.org).
  const ev = new MouseEvent("click", { bubbles: !create, cancelable: true, view: window, ctrlKey: true, button: 0 });
  setTimeout(() => { a.dispatchEvent(ev); if (create) a.remove(); }, create ? 50 : 400 + Math.random() * 600);
  return true;
}
async function clickNew(tabId, href, create) {
  const src = await chrome.tabs.get(tabId);
  const wid = src.windowId;
  if (!owned.has(wid) || !isOwnTab(wid, tabId)) throw new Error("Tab gehört nicht zur Sitzung");
  const allow = allowOf.get(wid);
  if (!allow) throw new Error("keine Positivliste für dieses Fenster");
  if (!chrome.contentSettings) throw new Error("contentSettings fehlt");
  const u = new URL(src.url);
  if (!/^https?:$/.test(u.protocol)) throw new Error("keine Webseite");
  const pattern = u.protocol + "//" + u.hostname + "/*";
  // Compare normalised: "https://host" and "https://host/" are the same address
  // (11.12.2026: the right tab was closed as a foreign popup).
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

// Guard 1: old park windows (hidden by the i3 rule, e.g. restored by Brave).
// If the user opens the profile, they are replaced by a normal, visible window.
// If the daemon is just starting (there is a fresh park page), they are only closed silently –
// a visible window would take the focus from the user in the middle of their work.
async function fixStrayParks() {
  const ws = await chrome.windows.getAll({ populate: true });
  const urlsOf = (w) => (w.tabs || []).map((t) => t.pendingUrl || t.url || "");
  const daemonStarting = ws.some((w) => urlsOf(w).some((u) => isPark(u) && freshLaunch(u)));
  for (const w of ws) {
    const urls = urlsOf(w);
    if (owned.has(w.id) || urls.length === 0) continue;
    if (urls.every(isPark) && !urls.some(freshLaunch)) {
      if (!daemonStarting) await chrome.windows.create({ url: "chrome://newtab/", focused: true });
      try { await chrome.windows.remove(w.id); } catch (_) {}
    }
  }
}

// Guard 2: if a tab the extension did not create opens in a noise window
// (e.g. an external link), the window belongs to the user from now on: close our own tab,
// release the window and report to the daemon so that it makes the window visible.
chrome.tabs.onCreated.addListener(async (tab) => {
  // The daemon is starting (also as a tab in an open window): connect or sign on again, so that it
  // can assign the park page to this profile.
  if (isPark(tab.pendingUrl || tab.url)) { if (port) sendHello(); else connect(); }
  const wid = tab.windowId;
  // Expected new tab from clickNew (link with target=_blank): take it over; other tabs the
  // page opens at the same moment (ad popups): close at once.
  if (expectNew && (tab.openerTabId === expectNew.src || wid === expectNew.wid)) {
    expectNew.onTab(tab);
    return;
  }
  if (!owned.has(wid) || isOwnTab(wid, tab.id)) return;
  // Own background tab being created (onCreated comes before the result of
  // chrome.tabs.create): only empty pages; openBg only sets the target address after the rule.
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

// The daemon's start windows (created with a fresh park page) – remembered across restarts of the
// service worker, because Brave may later replace the park page with another page.
async function launchWindows() {
  const r = await chrome.storage.session.get("launch");
  return new Set(r.launch || []);
}
async function markLaunch(id, on) {
  const set = await launchWindows();
  if (on) set.add(id); else set.delete(id);
  await chrome.storage.session.set({ launch: [...set] });
}

// Waking up: when the profile starts and when a window is opened (the daemon opens the profile).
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
// Brave sometimes swaps a tab's content (preloading) – then the tab ID changes.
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

// waitStart: true as soon as the tab starts loading or shows an address other than before
// (bfcache loads without "loading"); false after timeoutMs.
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

// --- Page functions (run in the page's context) ---

function pageLinks() {
  const out = [];
  const seen = new Set();
  // Links in open shadow roots too (web components, e.g. archive.org).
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
    // Footer and menus: hardly anyone clicks there while browsing.
    const ort = a.closest('footer, [role="contentinfo"], #footer, .footer, #navFooter') ? "fuss"
      : a.closest('nav, header, [role="navigation"], [role="banner"]') && !a.closest("article, main") ? "nav" : "";
    out.push({ href, text: (a.innerText || a.title || "").trim().slice(0, 120), rel: a.rel || "", ort });
    if (out.length >= 400) break;
  }
  const h1 = document.querySelector("h1");
  // <link rel="next"> in the head: only a hint which visible link is "next page".
  const nextHead = document.querySelector('link[rel~="next" i][href]');
  const rating = document.querySelector('meta[name="rating" i]');
  // Play area (F-N7): large visible canvas or large iframe that is neither a video player nor
  // an ad.
  const big = (el, w, h) => {
    const r = el.getBoundingClientRect();
    return r.width >= w && r.height >= h && r.bottom > 0 && r.top < innerHeight;
  };
  const noGame = /youtube|youtu\.be|vimeo|dailymotion|twitch|doubleclick|googlesyndication|adservice|amazon-adsystem|disqus|recaptcha|turnstile|captcha|consent|privacy|cmp|sourcepoint|didomi|usercentrics|onetrust|cookiebot|trustarc|quantcast|contentpass/i;
  const game = [...document.querySelectorAll("canvas")].some((c) => big(c, 400, 300)) ||
    [...document.querySelectorAll("iframe")].some((f) => big(f, 480, 320) && /^https?:/.test(f.src || "") && !noGame.test(f.src));
  // Captcha in an iframe above the page (DataDome, hCaptcha, Cloudflare, reCAPTCHA, Arkose, PerimeterX).
  const challengeRe = /captcha-delivery\.com|captcha|challenges\.cloudflare\.com|hcaptcha|arkoselabs|funcaptcha|perimeterx|px-cloud|px-cdn/i;
  const challenge = [...document.querySelectorAll("iframe")].some((f) => big(f, 300, 200) && challengeRe.test(f.src || ""));
  // Block page (bot/IP block, 7.4): short page text with a typical message.
  let blockpage = "";
  const body = document.body ? document.body.innerText : "";
  if (body.length < 4000) {
    const m = body.match(/blocked by network security|you(?:'|’)ve been blocked|you have been blocked|sorry, you have been blocked|access denied|request (?:has been )?blocked|error 1020|not authorized to view this page|zugriff verweigert|ihre anfrage wurde blockiert/i);
    if (m) blockpage = m[0];
    // Error page without any link, recognisable as such only by its title (eBay, 12.12.2026).
    else if (out.length === 0 && /^(error page|error \d{3}|fehlerseite|pardon our interruption)\b/i.test(document.title.trim())) blockpage = document.title.trim().slice(0, 60);
  }
  // Bot check above the content (YouTube video page without login, 07.12.2026): at the very top,
  // the page below is long.
  const bot = body.slice(0, 600).match(/confirm you(?:'|’)re not a bot|bestätigen, dass du kein bot bist|verify you(?:'|’)re not a bot/i);
  if (bot) blockpage = bot[0];
  return {
    blockpage, challenge,
    url: location.href, title: document.title, h1: h1 ? h1.innerText.trim().slice(0, 200) : "",
    rating: rating ? rating.content : "", links: out, next: nextHead ? nextHead.href : "", lang: document.documentElement.lang || "",
    visibility: document.visibilityState, focus: document.hasFocus(), game,
    doc: performance.timeOrigin, // same document = only a new view (web app), not reloaded
  };
}

// Types a search query into the search field according to plan (Go: internal/typing). Every
// character triggers keydown/input/keyup so that the search engine fetches suggestions. Submit
// only via a GET form of the same host (search form); otherwise the daemon takes over navigation.
// site: search field of an ordinary site (YouTube, Wikipedia, forums, libraries). Then only
// a plain search form: GET, same host, at most 5 fields, no password, e-mail or
// file field – anything else is not touched (F-N9).
async function pageType(keys, submit, site) {
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  let sel = 'textarea[name="q"], input[name="q"], input[type="search"], input[name="query"]';
  if (site) sel += ', input[name="search_query"], input[name="search"], input[name="s"], input[name="keywords"]';
  const searchForm = (f) => {
    if (!f) return true; // field without a form: search by the page's script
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
  performance.clearResourceTimings(); // the buffer only holds 250 entries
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

// Cookie banner (spec 7.4, F-N9): click the button with an exactly matching label –
// "reject all" or "accept all" depending on the persona. Only buttons whose whole text matches
// one of the phrasings; otherwise nothing. Runs in all frames (banners are often in an iframe).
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
  // Only with a cookie context around the button, never on age gates (F-X1c: do not bypass).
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
  // "Accept or subscribe" (PUR, contentpass): no reject, a paid offer instead, and the
  // consent replaces the page (hardly any links in the frame). A persona that declines leaves the
  // page (decision 07.12.2026); nothing is clicked.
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

// Video (F-N6): the largest visible video of the page. probe only reads; play starts it muted in
// the desired quality (YouTube player interface, hence in the page context "MAIN").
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
  // duration: 0 = not loaded yet (NaN), -1 = live stream (Infinity)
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

// pageMapPan: move the map (Google Maps) as with the mouse – drag or zoom with the wheel.
// The events go to the element in the middle of the map; Maps then writes the new view
// into the address (one visit per view in the history, as with the user).
async function pageMapPan(kind) {
  const before = location.href;
  const cx = window.innerWidth * (0.45 + Math.random() * 0.25);
  const cy = window.innerHeight * (0.35 + Math.random() * 0.3);
  const el = document.elementFromPoint(cx, cy);
  if (!el) return { found: false };
  const wait = (ms) => new Promise((r) => setTimeout(r, ms));
  const opt = (x, y, buttons) => ({ bubbles: true, cancelable: true, composed: true, view: window, clientX: x, clientY: y, screenX: x, screenY: y, button: 0, buttons, pointerId: 1, pointerType: "mouse", isPrimary: true });
  if (kind === "zoom") {
    const dir = Math.random() < 0.65 ? -1 : 1; // mostly zoom in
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
  // Visible hits first: the same address is often also in hidden menus/carousels.
  // Links in open shadow roots too (web components, e.g. archive.org).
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
  a.removeAttribute("target"); // stay in the same tab
  setTimeout(() => a.click(), 400 + Math.random() * 600);
  return true;
}

// now: inject at once instead of waiting for document_idle – pages that keep loading for long
// would otherwise run "links" into the 20 s limit (kindergesundheit-info.de, among others; 07.12.2026).
async function inPage(tabId, func, args = [], world = "ISOLATED", now = false) {
  const [res] = await chrome.scripting.executeScript({ target: { tabId }, func, args, world, injectImmediately: now });
  return res ? res.result : null;
}

// --- Daemon commands ---

async function onCommand(msg) {
  const reply = (data) => send({ id: msg.id, ok: true, ...data });
  const fail = (e) => send({ id: msg.id, ok: false, error: String(e && e.message ? e.message : e) });
  try {
    switch (msg.cmd) {
      case "open": {
        // First an empty page with a fixed title: the i3 rule recognises the window by it
        // and puts it into the scratchpad before it becomes visible. Only then load the target page.
        const w = await chrome.windows.create({ url: chrome.runtime.getURL("park.html"), focused: false, state: "normal", width: 1366, height: 768 });
        owned.add(w.id);
        const tab = w.tabs[0];
        ownTab(w.id, tab.id);
        await rememberOwned();
        if (msg.allow) { allowOf.set(w.id, msg.allow); await setGuard(tab.id, msg.allow); }
        await chrome.tabs.update(tab.id, { muted: true });
        await waitComplete(tab.id, 5000); // park.js must be listening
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
        // If the invisible link had no effect, the ordinary way.
        if (!(await started) && msg.fresh && !api) {
          const t = await chrome.tabs.get(msg.tabId);
          if (t.url === before && !t.pendingUrl && t.status === "complete") api = await go(msg.tabId, msg.url);
        }
        return reply({ api, loaded: await waitComplete(msg.tabId, msg.timeout || 30000) });
      }
      case "click": {
        // navigated: has the address changed? Some pages (routers, overlays) swallow the
        // click – then the daemon visits the target directly.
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
        // Open a link in a background tab (F-N4), like Ctrl+click: next to the tab, not active.
        // Create it empty first, then the allow list for the new tab, only then the address –
        // so no request slips past the rule.
        const src = await chrome.tabs.get(msg.tabId);
        const wid = src.windowId;
        if (!owned.has(wid) || !isOwnTab(wid, msg.tabId)) return fail("Tab gehört nicht zur Sitzung");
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
        // If a page happened to open an empty tab at the same moment, it was taken for ours
        // above: it has no rule and is closed at once.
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
        if (!isOwnTab(t.windowId, t.id)) return fail("Tab gehört nicht zur Sitzung");
        await chrome.tabs.update(t.id, { active: true });
        return reply({ loaded: await waitComplete(t.id, msg.timeout || 15000), url: t.url || "" });
      }
      case "closeTab": {
        const t = await chrome.tabs.get(msg.tabId);
        if (!isOwnTab(t.windowId, t.id)) return fail("Tab gehört nicht zur Sitzung");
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
        // Wait for the switch first: right after goBack the tab still reports "complete" for the
        // old page (LinkedIn, 07.12.2026: "back" seemingly stayed on the same page).
        const before = (await chrome.tabs.get(msg.tabId)).url;
        const started = waitStart(msg.tabId, before, 4000);
        await chrome.tabs.goBack(msg.tabId);
        const moved = await started;
        return reply({ moved, loaded: await waitComplete(msg.tabId, msg.timeout || 30000) });
      }
      case "closeOthers": {
        // Closes only what the daemon opened itself: park pages started from msg.since
        // (start time of the session), and remembered start windows. If a window consists only of
        // those, it is closed entirely, otherwise only the park tabs. The user's windows and tabs
        // stay untouched. msg.orphans: additionally windows that only contain empty new tabs
        // or park pages – leftovers of earlier sessions (the profile belongs to the daemon alone).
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
        // Load the extension's new code from disk (after updates).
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

clearGuards(); // leftovers after a crash of the service worker
connect();
