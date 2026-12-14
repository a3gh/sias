// Package vorgaben collects the values that determine how sias browses and plans
// (OPEN-SOURCE.md 9.1): probabilities, limits of reading, video and session times, thresholds
// for your presence. Every value is here exactly once; the packages read it from here. Later
// they are to be adjustable per installation – this is the one place for that.
//
// What belongs here: values that affect the behaviour and could be chosen differently without
// anything else in the program changing. What does not belong here:
//   - Values from the calibration (drive.Mix, calibrate.Stats) – they are per installation
//     already; drive.DefaultMix stays with its type as default without calibration.
//   - Format knowledge (transition codes of the history, the extension's protocol, build
//     numbers).
//   - Timeouts for commands to the extension and volume estimates (budget.PageBytes, Video*,
//     drive.GameBytes) as well as measurements about foreign sites (Maps: 1.2 views per move).
//   - Values only for test sessions (Options.TabTest, Options.MapsTest).
//   - Computation methods like the smoothing over neighbouring hours in schedule.
//   - Fixed waits for programs (Brave writes files, windows appear, a page loads slowly after
//     submitting, polling loops). Random waits meant to look human, on the other hand, are
//     here.
//
// Measurements in comments come from the developer's computer (with date); they justify the
// default but do not hold in general.
package vorgaben

import "time"

// Presence (activity, daemon).
const (
	// IdleLimit: whoever has made no input for longer counts as absent; new sessions only start
	// before that.
	IdleLimit = 5 * time.Minute
	// NachIdle: how long a running session may continue without your input (reading and videos
	// without a key press). A screen lock ends it at once.
	NachIdle = 15 * time.Minute
)

// Session planning (schedule).
const (
	// Limits of the session duration.
	MinSession = 3 * time.Minute
	MaxSession = 150 * time.Minute
	// MinLaufzeit: below this many hours of uptime sias plans by the weekly profile instead of per
	// operating hour.
	MinLaufzeit = 20.0
	// Glaett: hours of uptime with which every hour is pulled towards the total rate (few
	// observations of an hour fluctuate a lot).
	Glaett = 3.0
	// AktivMin, AktivMax: limits for the share of the uptime in which you browse (the compensation
	// in mode parallel is 1/Aktiv).
	AktivMin = 0.2
	AktivMax = 1.0
	// Boost: factor during activity without uptime data (weekly profile); also the lower limit of
	// the factor with uptime.
	Boost = 1.5
	// WeckMin, WeckSpanne: earliest wake-up after a decision (WeckMin to WeckMin+WeckSpanne,
	// uniform).
	WeckMin    = 20 * time.Second
	WeckSpanne = 10 * time.Second
	// WeckRauschen, DauerRauschen: random addition to wake-up time and session duration (uniform up
	// to this value), so that nothing lies on round times.
	WeckRauschen  = time.Second
	DauerRauschen = 30 * time.Second
)

// Service (daemon).
const (
	// RecalibrateAfter: age of the calibration from which the daemon recalibrates.
	RecalibrateAfter = 7 * 24 * time.Hour
	// CaptchaPause: how long sias rests after a search engine demanded a captcha.
	CaptchaPause = 6 * time.Hour
	// AdultMax: personas with a higher adult share stay out of the mix as long as safety filter v1
	// blocks adult content for everyone (allow list F-X1a missing).
	AdultMax = 0.1
	// After FehlerFolge failed sessions in a row the service rests FehlerPauseMin to
	// FehlerPauseMin+FehlerPauseSpanne minutes (7.4: errors lead to a pause, never to endless
	// loops).
	FehlerFolge       = 3
	FehlerPauseMin    = 20
	FehlerPauseSpanne = 40
	// Network watch: interval of the latency measurements in ms (NetzPruefMs to …+NetzPruefSpanneMs).
	NetzPruefMs       = 20000
	NetzPruefSpanneMs = 20000
)

// Data volume (budget): default limits (proposal from 7.1), in MB.
const (
	DefaultDayMB   = 10 * 1024
	DefaultMonthMB = 200 * 1024
)

// Evaluation of your history (calibrate): what counts as session, pause and view.
const (
	// SessionGap separates sessions.
	SessionGap = 30 * time.Minute
	// PauseAb: from this gap on the time before a new page counts as a pause.
	PauseAb = 2 * time.Minute
	// AnsichtAb: shorter gaps between views are address changes by script, not a view someone
	// reads (developer: 62 % below 3 s, half below 1 s; 13.12.2026).
	AnsichtAb = time.Second
	// Check pages (sias captchas): entries of the same host closer together than PruefGruppe are
	// one event; let through if the host follows within PruefDurch without a check mark.
	PruefGruppe = time.Minute
	PruefDurch  = 20 * time.Second
)

// Reading times (drive).
const (
	// Page types (F-N2), factor on the dwell time (median 25 s) without calibration.
	DwellSearch  = 0.35 // median ≈ 9 s
	DwellHome    = 0.6  // median ≈ 15 s
	DwellArticle = 1.4  // median ≈ 35 s
	// LeseMin, LeseMax: limits of a reading time in seconds. Nobody reads longer than 5 min in one
	// go; the pause covers that (start page 10 min for the developer, 12.12.2026).
	LeseMin = 1.5
	LeseMax = 300.0
	// Views in web apps: limits for median (s) and spread from the calibration.
	AnsichtMedianMin = 1.5
	AnsichtMedianMax = 30.0
	AnsichtSigmaMin  = 0.6
	AnsichtSigmaMax  = 1.4
	// Reading time without calibration: log-normal with median DwellMedian (s), spread DwellSigma,
	// limited to DwellMin to DwellMax (s); the factors Dwell* per page type on top.
	DwellMedian = 25.0
	DwellSigma  = 0.9
	DwellMin    = 4.0
	DwellMax    = 600.0
	// With calibration: articles, threads and book pages a little longer than other pages (the
	// measured median covers both; developer: deep pages in front 1.2 times as long, 12.12.2026).
	LeseFaktorSeite   = 0.9
	LeseFaktorArtikel = 1.1
	// Pauses: length log-normal around the calibration's median, at most PauseLaengeMax (s).
	PauseSigma     = 0.6
	PauseLaengeMax = 1200.0
	// MinLinksTab: a share from the calibration needs this many cases, otherwise the default
	// applies.
	MinLinksTab = 50
)

// Plausible ranges for values from the calibration (drive.MixFromStats). If your history lies
// outside, the limit applies.
const (
	SuchenMin         = 0.02 // share of searches among the actions
	SuchenMax         = 0.15
	EinstiegMin       = 0.04 // typed or bookmark
	EinstiegMax       = 0.2
	OmniboxMin        = 0.1 // share of searches via the address bar
	OmniboxMax        = 0.9
	NeuerTabGleichMin = 0.1 // links to the same site in a new tab
	NeuerTabMin       = 0.05
	NeuerTabMax       = 0.9
	LesezeitMedianMin = 4.0 // s; start pages often simply stay open
	LesezeitMedianMax = 30.0
	LesezeitSigmaMin  = 0.6
	LesezeitSigmaMax  = 1.4
	// PauseAnteil: part of the gaps above PauseAb that counts as a pause (about a quarter of them
	// are long reading times already); at most PauseMax per page, median at most PauseMedianMax (s).
	PauseAnteil    = 0.75
	PauseMax       = 0.25
	PauseMedianMax = 600.0
	TrefferMin     = 0.1 // open a result after a search
	TrefferMax     = 0.9
	ErneutMax      = 0.6 // otherwise search again
	// Maps: only from MinSitzungenKarte sessions in the history on; share of sessions with a trip
	// at most KarteMax, median of the views per trip in KarteAnsichtenMin to …Max.
	MinSitzungenKarte = 30
	KarteMax          = 0.5
	KarteAnsichtenMin = 3.0
	KarteAnsichtenMax = 60.0
)

// Loading and clicking (drive).
const (
	ClickLag      = 1200 * time.Millisecond // from the command until the page appears (scrolling there, click)
	MaxTakeWait   = 6 * time.Second
	MaxLoadCredit = 8 * time.Second
	// PatienceLo, PatienceHi: the persona waits at most this long for a page, then goes back
	// (abort while loading).
	PatienceLo = 15 * time.Second
	PatienceHi = 35 * time.Second
)

// Manual actions (drive): random waits in ms, each base + uniform [0, span).
const (
	// Scrolling: interval of the steps (the extension draws between min and max); a little calmer
	// on game pages.
	ScrollMinDelayMs      = 600
	ScrollMaxDelayMs      = 2500
	ScrollSpielMinDelayMs = 800
	// Reading: one step per ScrollAlleSek seconds of remaining time, at most ScrollMaxMin+[0,
	// ScrollMaxSpanne) steps; below ScrollAb remaining time none at all (quick click onwards).
	ScrollAlleSek   = 3
	ScrollMaxMin    = 2
	ScrollMaxSpanne = 6
	ScrollAb        = 800 * time.Millisecond
	// After a video scroll briefly below it (comments, recommendations).
	ScrollVideoMin    = 1
	ScrollVideoSpanne = 3
	// Reaction after a page has appeared.
	ReaktionMs       = 50
	ReaktionSpanneMs = 600
	// Pausing in front of an error page before the persona makes a new entry.
	InnehaltenMs       = 2000
	InnehaltenSpanneMs = 4000
	// Checking whether a page is a game (twice).
	SpielNachsehenMs       = 2000
	SpielNachsehenSpanneMs = 1500
	// Waiting whether a captcha check resolves by itself (up to three times).
	CaptchaWarteMs       = 3500
	CaptchaWarteSpanneMs = 1000
	// Letting Google Maps load before the map is moved.
	MapsLadenMs       = 2500
	MapsLadenSpanneMs = 2500
	// Start page check (sias drive -startseiten -testinstanz): let the page load.
	PruefLadenMs       = 2500
	PruefLadenSpanneMs = 2000
)

// Typing (typing): intervals between keys log-normal around TippMedianMs with spread TippSigma,
// limited to TippMinMs to TippMaxMs; factors for the first key, the start of a word, after an
// error and when deleting.
const (
	TippMedianMs   = 170.0 // practised touch typist
	TippSigma      = 0.45
	TippMinMs      = 35.0
	TippMaxMs      = 4000.0
	TippErsteTaste = 2.5
	TippWortanfang = 1.4
	TippNachFehler = 1.2
	TippLoeschen   = 0.7
	// thinking pause at a word boundary: share and length.
	TippDenkpause    = 0.12
	TippDenkMs       = 400
	TippDenkSpanneMs = 1500
	// Typos per letter; afterwards up to TippWeiterMax further characters until the error is
	// noticed, then noticing and deleting.
	TippFehler           = 0.035
	TippWeiterMax        = 2
	TippBemerkenMs       = 250
	TippBemerkenSpanneMs = 500
)

// Tabs (drive). At most MaxBgTabs extra tabs (7.2: RAM).
const (
	MaxBgTabs  = 2
	BgOpenRate = 0.12 // when following a link, additionally open a link in the background
	BgSwitch   = 0.35 // after reading, switch to an open background tab
	BgKeepOld  = 0.3  // keep the previous tab open instead of closing it
	ReloadRate = 0.015
)

// Link choice (drive): weight of links in footer and menus as well as on pages about the site
// itself (imprint, help, jobs …) compared to links in the content (1).
const (
	LinkFuss = 0.005
	LinkNav  = 0.4
	// Further factors: start page of the same site, parent page, video on YouTube, link text in a
	// script the persona does not read.
	LinkStartseite  = 0.15
	LinkElternseite = 0.3
	LinkVideo       = 3.0
	LinkUnlesbar    = 0.03
	// Link texts longer than LinkTitelAb characters (article, thread titles) get LinkTitel added.
	LinkTitelAb = 15
	LinkTitel   = 1.0
	// SpracheMin: sias does not choose languages with a smaller share of the persona for
	// follow-up searches.
	SpracheMin = 0.1
	// RelevanzAndere: weight of other areas' topics when discovering (session area: 1).
	RelevanzAndere = 0.25
)

// Topics and searches (drive).
const (
	TopicStay   = 0.7  // share of entries/searches in the current area
	TopicSwitch = 0.25 // share of digressions after which the session's topic changes
	// CrossLang: share of follow-up searches in the same area that switch to another language (F-P9).
	CrossLang = 0.3
	// Link choice by topic: weight of an area's topics, the session area's clearly more.
	ThemaGewicht        = 4.0
	ThemaGewichtSitzung = 12.0
	// Growing search terms (F-D2).
	LearnedQueryShare = 0.4  // share of searches with a learned term, if there are any
	VaryLearned       = 0.25 // sometimes vary learned terms
	VaryFixed         = 0.15 // fixed terms less often
	// kind of variation (discover.Vary): extra word, otherwise a year, otherwise drop the last word.
	VaryZusatz           = 0.55
	VaryJahr             = 0.2
	MaxRelatedPerPage    = 8
	MaxCandidatesPerPage = 20
	// Search on sites.
	SiteSearchRate  = 0.05 // share of the actions after reading a page
	SiteSearchType  = 0.75 // share that types into the search field (instead of the search address directly)
	SiteSearchStart = 0.6  // on start pages focused on search (YouTube): search instead of click
)

// Slow shift of preferences (drive): strength of the noise over the weeks.
const (
	AreaDriftAmp = 0.35 // areas: factor about 0.7 to 1.4
	SeedDriftAmp = 0.9  // start pages: a few favourite pages that change slowly
)

// Paging (drive): probabilities for starting a run if the page has a next page.
const (
	PageStart       = 0.35 // content pages (thread, book, list)
	PageStartSearch = 0.08 // results page of a search engine: rarely page 2
	PageMean        = 4.0  // mean length of a run (pages)
	PageMax         = 40   // upper limit of a run
)

// Videos (drive).
const (
	VideoMinLen   = 20.0             // shorter clips (previews, background videos) do not count (s)
	VideoWatch    = 0.8              // share of video pages on which the persona watches
	VideoBounce   = 0.3              // of those: abort after a short time
	VideoMax      = 25 * time.Minute // longest watching in one go
	VideoCheckMin = 20 * time.Second // interval of the state queries
	VideoCheckMax = 45 * time.Second
	// Short look (after an abort and on start pages): VideoKurzMin to
	// VideoKurzMin+VideoKurzSpanne seconds.
	VideoKurzMin    = 8
	VideoKurzSpanne = 50
	// Otherwise a share between VideoTeilMin and VideoTeilMin+VideoTeilSpanne of the video, in
	// VideoGanz of the cases to the end.
	VideoTeilMin    = 0.2
	VideoTeilSpanne = 0.8
	VideoGanz       = 0.25
)

// Google Maps (drive).
const (
	MapsAusflug = 0.2 // per opportunity: trip to the map if one is planned for the session
	MapsZoom    = 0.3 // share of map moves that zoom instead of pan
	// Glance after a move in ms: mostly MapsBlickMs+[0, MapsBlickSpanneMs), in MapsGenau of the
	// cases MapsGenauMs+[0, MapsGenauSpanneMs).
	MapsBlickMs       = 100
	MapsBlickSpanneMs = 900
	MapsGenau         = 0.2
	MapsGenauMs       = 2000
	MapsGenauSpanneMs = 6000
	// Number of moves per trip: log-normal around the calibration's median.
	MapsSigma    = 1.4
	MapsMovesMin = 2
	MapsMovesMax = 50
)

// Game pages (drive): lingering log-normal, median GameMedian (s), limited to GameMin to
// GameMax (s).
const (
	GameMedian = 150.0
	GameSigma  = 0.6
	GameMin    = 40.0
	GameMax    = 720.0
	GameScroll = 0.4 // share of game pages on which the persona scrolls once
)
