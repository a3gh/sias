// Package vorgaben sammelt die Werte, die bestimmen, wie sias surft und plant (OPEN-SOURCE.md 9.1):
// Wahrscheinlichkeiten, Grenzen von Lese-, Video- und Sitzungszeiten, Schwellen für deine
// Anwesenheit. Hier steht jeder Wert genau einmal; die Pakete lesen ihn von hier. Später sollen
// sie sich je Installation einstellen lassen – dafür ist dies die eine Stelle.
//
// Was hierher gehört: Werte mit Wirkung auf das Verhalten, die man anders wählen könnte, ohne
// dass sich am Programm etwas anderes ändert. Was nicht hierher gehört:
//   - Werte aus der Kalibrierung (drive.Mix, calibrate.Stats) – die sind schon je Installation;
//     drive.DefaultMix bleibt als Vorgabe ohne Kalibrierung bei seinem Typ.
//   - Formatwissen (Übergangscodes der History, Protokoll der Erweiterung, Build-Nummern).
//   - Zeitlimits für Befehle an die Erweiterung und Volumen-Schätzungen (budget.PageBytes, Video*,
//     drive.GameBytes) sowie Messwerte über fremde Seiten (Maps: 1,2 Ansichten je Bewegung).
//   - Werte nur für Testsitzungen (Options.TabTest, Options.MapsTest).
//   - Rechenverfahren wie die Glättung über Nachbarstunden in schedule.
//   - Feste Wartezeiten auf Programme (Brave schreibt Dateien, Fenster erscheinen, eine Seite lädt
//     nach dem Abschicken langsam, Abfrage-Schleifen). Zufällige Wartezeiten, die wie ein Mensch
//     wirken sollen, stehen dagegen hier.
//
// Messwerte in Kommentaren stammen vom Rechner des Entwicklers (Datum dabei); sie begründen die
// Vorgabe, gelten aber nicht allgemein.
package vorgaben

import "time"

// Anwesenheit (activity, daemon).
const (
	// IdleLimit: Wer länger keine Eingabe gemacht hat, gilt als abwesend; neue Sitzungen beginnen
	// nur davor.
	IdleLimit = 5 * time.Minute
	// NachIdle: so lange darf eine laufende Sitzung ohne deine Eingabe weiterlaufen (Lesen und
	// Videos ohne Tastendruck). Eine Bildschirmsperre beendet sie sofort.
	NachIdle = 15 * time.Minute
)

// Planung der Sitzungen (schedule).
const (
	// Grenzen der Sitzungsdauer.
	MinSession = 3 * time.Minute
	MaxSession = 150 * time.Minute
	// MinLaufzeit: Unter so vielen Stunden Laufzeit plant sias nach dem Wochenprofil statt je
	// Betriebsstunde.
	MinLaufzeit = 20.0
	// Glaett: Stunden Laufzeit, mit denen jede Stunde zur Gesamtrate hin gezogen wird (wenige
	// Beobachtungen einer Stunde schwanken stark).
	Glaett = 3.0
	// AktivMin, AktivMax: Grenzen für den Anteil der Laufzeit, in der du surfst (Ausgleich im Modus
	// parallel ist 1/Aktiv).
	AktivMin = 0.2
	AktivMax = 1.0
	// Boost: Faktor bei Aktivität ohne Laufzeitdaten (Wochenprofil); zugleich Untergrenze des
	// Faktors mit Laufzeit.
	Boost = 1.5
	// WeckMin, WeckSpanne: frühestes Wiederaufwachen nach einer Entscheidung (WeckMin bis
	// WeckMin+WeckSpanne, gleichverteilt).
	WeckMin    = 20 * time.Second
	WeckSpanne = 10 * time.Second
	// WeckRauschen, DauerRauschen: zufälliger Zuschlag auf Weckzeit und Sitzungsdauer
	// (gleichverteilt bis zu diesem Wert), damit nichts auf glatten Zeiten liegt.
	WeckRauschen  = time.Second
	DauerRauschen = 30 * time.Second
)

// Dienst (daemon).
const (
	// RecalibrateAfter: Alter der Kalibrierung, ab dem der Daemon neu kalibriert.
	RecalibrateAfter = 7 * 24 * time.Hour
	// CaptchaPause: so lange ruht sias, nachdem eine Suchmaschine ein Captcha verlangt hat.
	CaptchaPause = 6 * time.Hour
	// AdultMax: Personas mit höherem Erwachsenen-Anteil bleiben aus der Mischung, solange der
	// Safety-Filter v1 Erwachseneninhalte für alle sperrt (Positivliste F-X1a fehlt).
	AdultMax = 0.1
	// Nach FehlerFolge gescheiterten Sitzungen in Folge ruht der Dienst FehlerPauseMin bis
	// FehlerPauseMin+FehlerPauseSpanne Minuten (7.4: Fehler führen zu Pause, nie zu Dauerschleifen).
	FehlerFolge       = 3
	FehlerPauseMin    = 20
	FehlerPauseSpanne = 40
	// Netzwächter: Abstand der Latenzmessungen in ms (NetzPruefMs bis …+NetzPruefSpanneMs).
	NetzPruefMs       = 20000
	NetzPruefSpanneMs = 20000
)

// Datenvolumen (budget): Standardgrenzen (Vorschlag aus 7.1), in MB.
const (
	DefaultDayMB   = 10 * 1024
	DefaultMonthMB = 200 * 1024
)

// Auswertung deines Verlaufs (calibrate): Was als Sitzung, Pause und Ansicht zählt.
const (
	// SessionGap trennt Sitzungen.
	SessionGap = 30 * time.Minute
	// PauseAb: ab diesem Abstand gilt die Zeit vor einer neuen Seite als Pause.
	PauseAb = 2 * time.Minute
	// AnsichtAb: Kürzere Abstände zwischen Ansichten sind Adressänderungen per Skript, keine
	// Ansicht, die jemand liest (Entwickler: 62 % unter 3 s, die Hälfte unter 1 s; 13.12.2026).
	AnsichtAb = time.Second
	// Prüfseiten (sias captchas): Einträge desselben Hosts mit kürzerem Abstand als PruefGruppe
	// sind ein Ereignis; durchgelassen, wenn der Host binnen PruefDurch ohne Prüfmerkmal folgt.
	PruefGruppe = time.Minute
	PruefDurch  = 20 * time.Second
)

// Lesezeiten (drive).
const (
	// Seitentypen (F-N2), Faktor auf die Verweildauer (Median 25 s) ohne Kalibrierung.
	DwellSearch  = 0.35 // Median ≈ 9 s
	DwellHome    = 0.6  // Median ≈ 15 s
	DwellArticle = 1.4  // Median ≈ 35 s
	// LeseMin, LeseMax: Grenzen einer Lesezeit in Sekunden. Länger als 5 min liest niemand am
	// Stück, das deckt die Pause ab (Startseite 10 min beim Entwickler, 12.12.2026).
	LeseMin = 1.5
	LeseMax = 300.0
	// Ansichten in Web-Apps: Grenzen für Median (s) und Streuung aus der Kalibrierung.
	AnsichtMedianMin = 1.5
	AnsichtMedianMax = 30.0
	AnsichtSigmaMin  = 0.6
	AnsichtSigmaMax  = 1.4
	// Lesezeit ohne Kalibrierung: Log-Normal mit Median DwellMedian (s), Streuung DwellSigma,
	// begrenzt auf DwellMin bis DwellMax (s); die Faktoren Dwell* je Seitentyp darauf.
	DwellMedian = 25.0
	DwellSigma  = 0.9
	DwellMin    = 4.0
	DwellMax    = 600.0
	// Mit Kalibrierung: Artikel, Threads und Buchseiten etwas länger als andere Seiten (der
	// gemessene Median umfasst beide; Entwickler: tiefe Seiten 1,2-mal so lange vorn, 12.12.2026).
	LeseFaktorSeite   = 0.9
	LeseFaktorArtikel = 1.1
	// Pausen: Länge log-normal um den Median der Kalibrierung, höchstens PauseLaengeMax (s).
	PauseSigma     = 0.6
	PauseLaengeMax = 1200.0
	// MinLinksTab: so viele Fälle braucht ein Anteil aus der Kalibrierung, sonst gilt der
	// Vorgabewert.
	MinLinksTab = 50
)

// Plausible Bereiche für Werte aus der Kalibrierung (drive.MixFromStats). Liegt dein Verlauf
// außerhalb, gilt die Grenze.
const (
	SuchenMin         = 0.02 // Anteil der Suchen an den Aktionen
	SuchenMax         = 0.15
	EinstiegMin       = 0.04 // getippt oder Lesezeichen
	EinstiegMax       = 0.2
	OmniboxMin        = 0.1 // Anteil der Suchen über die Adressleiste
	OmniboxMax        = 0.9
	NeuerTabGleichMin = 0.1 // Links auf derselben Website im neuen Tab
	NeuerTabMin       = 0.05
	NeuerTabMax       = 0.9
	LesezeitMedianMin = 4.0 // s; Startseiten bleiben oft einfach offen
	LesezeitMedianMax = 30.0
	LesezeitSigmaMin  = 0.6
	LesezeitSigmaMax  = 1.4
	// PauseAnteil: Teil der Abstände über PauseAb, der als Pause gilt (etwa ein Viertel davon sind
	// schon lange Lesezeiten); höchstens PauseMax je Seite, Median höchstens PauseMedianMax (s).
	PauseAnteil    = 0.75
	PauseMax       = 0.25
	PauseMedianMax = 600.0
	TrefferMin     = 0.1 // nach einer Suche einen Treffer öffnen
	TrefferMax     = 0.9
	ErneutMax      = 0.6 // sonst erneut suchen
	// Karten: erst ab MinSitzungenKarte Sitzungen im Verlauf; Anteil der Sitzungen mit Ausflug
	// höchstens KarteMax, Median der Ansichten je Ausflug in KarteAnsichtenMin bis …Max.
	MinSitzungenKarte = 30
	KarteMax          = 0.5
	KarteAnsichtenMin = 3.0
	KarteAnsichtenMax = 60.0
)

// Laden und Klicken (drive).
const (
	ClickLag      = 1200 * time.Millisecond // vom Befehl bis zum Erscheinen der Seite (Hinscrollen, Klick)
	MaxTakeWait   = 6 * time.Second
	MaxLoadCredit = 8 * time.Second
	// PatienceLo, PatienceHi: so lange wartet die Persona höchstens auf eine Seite, dann geht sie
	// zurück (Abbruch während des Ladens).
	PatienceLo = 15 * time.Second
	PatienceHi = 35 * time.Second
)

// Handgriffe (drive): zufällige Wartezeiten in ms, jeweils Basis + gleichverteilt [0, Spanne).
const (
	// Scrollen: Abstand der Schritte (die Erweiterung zieht zwischen min und max); auf
	// Spielseiten etwas ruhiger.
	ScrollMinDelayMs      = 600
	ScrollMaxDelayMs      = 2500
	ScrollSpielMinDelayMs = 800
	// Lesen: ein Schritt je ScrollAlleSek Sekunden Restzeit, höchstens ScrollMaxMin+[0,
	// ScrollMaxSpanne) Schritte; unter ScrollAb Restzeit gar nicht (schneller Weiterklick).
	ScrollAlleSek   = 3
	ScrollMaxMin    = 2
	ScrollMaxSpanne = 6
	ScrollAb        = 800 * time.Millisecond
	// Nach einem Video kurz darunter scrollen (Kommentare, Empfehlungen).
	ScrollVideoMin    = 1
	ScrollVideoSpanne = 3
	// Reaktion, nachdem eine Seite erschienen ist.
	ReaktionMs       = 50
	ReaktionSpanneMs = 600
	// Innehalten vor einer Fehlerseite, bevor die Persona neu einsteigt.
	InnehaltenMs       = 2000
	InnehaltenSpanneMs = 4000
	// Nachsehen, ob eine Seite ein Spiel ist (zweimal).
	SpielNachsehenMs       = 2000
	SpielNachsehenSpanneMs = 1500
	// Warten, ob sich eine Captcha-Prüfung von selbst erledigt (bis zu dreimal).
	CaptchaWarteMs       = 3500
	CaptchaWarteSpanneMs = 1000
	// Google Maps laden lassen, bevor die Karte bewegt wird.
	MapsLadenMs       = 2500
	MapsLadenSpanneMs = 2500
	// Startseiten-Prüfung (sias drive -startseiten -testinstanz): Seite laden lassen.
	PruefLadenMs       = 2500
	PruefLadenSpanneMs = 2000
)

// Tippen (typing): Abstände zwischen Tasten log-normal um TippMedianMs mit Streuung TippSigma,
// begrenzt auf TippMinMs bis TippMaxMs; Faktoren für die erste Taste, den Wortanfang, nach einem
// Fehler und beim Löschen.
const (
	TippMedianMs   = 170.0 // geübter Zehn-Finger-Tipper
	TippSigma      = 0.45
	TippMinMs      = 35.0
	TippMaxMs      = 4000.0
	TippErsteTaste = 2.5
	TippWortanfang = 1.4
	TippNachFehler = 1.2
	TippLoeschen   = 0.7
	// Denkpause an einer Wortgrenze: Anteil und Länge.
	TippDenkpause    = 0.12
	TippDenkMs       = 400
	TippDenkSpanneMs = 1500
	// Tippfehler je Buchstabe; danach bis zu TippWeiterMax weitere Zeichen, bis der Fehler
	// auffällt, dann Bemerken und Löschen.
	TippFehler           = 0.035
	TippWeiterMax        = 2
	TippBemerkenMs       = 250
	TippBemerkenSpanneMs = 500
)

// Tabs (drive). Höchstens MaxBgTabs zusätzliche Tabs (7.2: RAM).
const (
	MaxBgTabs  = 2
	BgOpenRate = 0.12 // beim Link-Folgen zusätzlich einen Link im Hintergrund öffnen
	BgSwitch   = 0.35 // nach dem Lesen zu einem offenen Hintergrund-Tab wechseln
	BgKeepOld  = 0.3  // den bisherigen Tab dabei offen lassen statt schließen
	ReloadRate = 0.015
)

// Linkwahl (drive): Gewicht von Links in Fußzeile und Menüs sowie auf Seiten über die Website
// selbst (Impressum, Hilfe, Jobs …) gegenüber Links im Inhalt (1).
const (
	LinkFuss = 0.005
	LinkNav  = 0.4
	// Weitere Faktoren: Startseite derselben Website, übergeordnete Seite, Video auf YouTube,
	// Linktext in einer Schrift, die die Persona nicht liest.
	LinkStartseite  = 0.15
	LinkElternseite = 0.3
	LinkVideo       = 3.0
	LinkUnlesbar    = 0.03
	// Linktexte länger als LinkTitelAb Zeichen (Artikel-, Thread-Titel) bekommen LinkTitel dazu.
	LinkTitelAb = 15
	LinkTitel   = 1.0
	// SpracheMin: Sprachen mit kleinerem Anteil der Persona wählt sias für Folgesuchen nicht.
	SpracheMin = 0.1
	// RelevanzAndere: Gewicht der Themen anderer Bereiche beim Entdecken (Sitzungsbereich: 1).
	RelevanzAndere = 0.25
)

// Themen und Suchen (drive).
const (
	TopicStay   = 0.7  // Anteil der Einstiege/Suchen im aktuellen Bereich
	TopicSwitch = 0.25 // Anteil der Ausflüge, nach denen das Thema der Sitzung wechselt
	// CrossLang: Anteil der Folgesuchen im selben Bereich, die in eine andere Sprache wechseln (F-P9).
	CrossLang = 0.3
	// Linkwahl nach Thema: Gewicht der Themen eines Bereichs, des Sitzungsbereichs deutlich mehr.
	ThemaGewicht        = 4.0
	ThemaGewichtSitzung = 12.0
	// Wachsende Suchbegriffe (F-D2).
	LearnedQueryShare = 0.4  // Anteil der Suchen mit einem gelernten Begriff, wenn es welche gibt
	VaryLearned       = 0.25 // gelernte Begriffe manchmal abwandeln
	VaryFixed         = 0.15 // feste Begriffe seltener
	// Art der Abwandlung (discover.Vary): Zusatzwort, sonst Jahreszahl, sonst letztes Wort weg.
	VaryZusatz           = 0.55
	VaryJahr             = 0.2
	MaxRelatedPerPage    = 8
	MaxCandidatesPerPage = 20
	// Suche auf Websites.
	SiteSearchRate  = 0.05 // Anteil der Aktionen nach dem Lesen einer Seite
	SiteSearchType  = 0.75 // Anteil, der im Suchfeld tippt (statt Such-Adresse direkt)
	SiteSearchStart = 0.6  // auf Startseiten mit Suchschwerpunkt (YouTube): Suche statt Klick
)

// Langsame Verschiebung der Vorlieben (drive): Stärke des Rauschens über die Wochen.
const (
	AreaDriftAmp = 0.35 // Bereiche: Faktor etwa 0,7 bis 1,4
	SeedDriftAmp = 0.9  // Startseiten: wenige Lieblingsseiten, die langsam wechseln
)

// Blättern (drive): Wahrscheinlichkeiten für den Beginn eines Laufs, wenn die Seite eine nächste
// Seite hat.
const (
	PageStart       = 0.35 // Inhaltsseiten (Thread, Buch, Liste)
	PageStartSearch = 0.08 // Ergebnisseite einer Suchmaschine: selten Seite 2
	PageMean        = 4.0  // mittlere Länge eines Laufs (Seiten)
	PageMax         = 40   // Obergrenze eines Laufs
)

// Videos (drive).
const (
	VideoMinLen   = 20.0             // kürzere Clips (Vorschauen, Hintergrundvideos) zählen nicht (s)
	VideoWatch    = 0.8              // Anteil der Videoseiten, auf denen geschaut wird
	VideoBounce   = 0.3              // davon: Abbruch nach kurzer Zeit
	VideoMax      = 25 * time.Minute // längstes Zuschauen am Stück
	VideoCheckMin = 20 * time.Second // Abstand der Zustandsabfragen
	VideoCheckMax = 45 * time.Second
	// Kurz reingeschaut (nach Abbruch und auf Startseiten): VideoKurzMin bis
	// VideoKurzMin+VideoKurzSpanne Sekunden.
	VideoKurzMin    = 8
	VideoKurzSpanne = 50
	// Sonst ein Anteil zwischen VideoTeilMin und VideoTeilMin+VideoTeilSpanne des Videos, in
	// VideoGanz der Fälle bis zum Ende.
	VideoTeilMin    = 0.2
	VideoTeilSpanne = 0.8
	VideoGanz       = 0.25
)

// Google Maps (drive).
const (
	MapsAusflug = 0.2 // je Gelegenheit: Ausflug zur Karte, wenn für die Sitzung einer geplant ist
	MapsZoom    = 0.3 // Anteil der Kartenbewegungen, die zoomen statt verschieben
	// Blick nach einer Bewegung in ms: meist MapsBlickMs+[0, MapsBlickSpanneMs), in MapsGenau der
	// Fälle MapsGenauMs+[0, MapsGenauSpanneMs).
	MapsBlickMs       = 100
	MapsBlickSpanneMs = 900
	MapsGenau         = 0.2
	MapsGenauMs       = 2000
	MapsGenauSpanneMs = 6000
	// Zahl der Bewegungen je Ausflug: log-normal um den Median der Kalibrierung.
	MapsSigma    = 1.4
	MapsMovesMin = 2
	MapsMovesMax = 50
)

// Spieleseiten (drive): Verweilen log-normal, Median GameMedian (s), begrenzt auf GameMin bis
// GameMax (s).
const (
	GameMedian = 150.0
	GameSigma  = 0.6
	GameMin    = 40.0
	GameMax    = 720.0
	GameScroll = 0.4 // Anteil der Spielseiten, auf denen einmal gescrollt wird
)
