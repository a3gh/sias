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
//   - Zeitlimits für Befehle an die Erweiterung und Volumen-Schätzungen (budget.PageBytes, Video*).
//   - Noch nicht gesammelt: kleine Wartezeiten zwischen einzelnen Handgriffen (Scroll-, Tipp- und
//     Ladepausen in drive, typing, captcha, seedcheck) und Wartezeiten bei Fehlern (daemon,
//     netwatch).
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
	// MinLinksTab: so viele Fälle braucht ein Anteil aus der Kalibrierung, sonst gilt der
	// Vorgabewert.
	MinLinksTab = 50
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
)

// Themen und Suchen (drive).
const (
	TopicStay   = 0.7  // Anteil der Einstiege/Suchen im aktuellen Bereich
	TopicSwitch = 0.25 // Anteil der Ausflüge, nach denen das Thema der Sitzung wechselt
	// CrossLang: Anteil der Folgesuchen im selben Bereich, die in eine andere Sprache wechseln (F-P9).
	CrossLang = 0.3
	// Wachsende Suchbegriffe (F-D2).
	LearnedQueryShare    = 0.4  // Anteil der Suchen mit einem gelernten Begriff, wenn es welche gibt
	VaryLearned          = 0.25 // gelernte Begriffe manchmal abwandeln
	VaryFixed            = 0.15 // feste Begriffe seltener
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
)

// Spieleseiten (drive).
const GameScroll = 0.4 // Anteil der Spielseiten, auf denen einmal gescrollt wird
