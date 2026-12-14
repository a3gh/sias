package identity

// Pools for generated identities: names and descriptions like those of ordinary small
// extensions, each with a word for the host name. Deliberately unspectacular; a user can
// later replace them (sias setup).
type nameEntry struct{ name, desc, host string }

var names = []nameEntry{
	{"Reading List Helper", "Keep track of articles to read later", "readinglist"},
	{"Tab Notes", "Small notes for open tabs", "tabnotes"},
	{"Page Saver", "Save pages for later", "pagesaver"},
	{"Quiet Tabs", "Mute and tidy up tabs", "quiettabs"},
	{"Simple Bookmarks", "A simpler way to keep bookmarks", "simplebookmarks"},
	{"Read Later", "Collect pages to read later", "readlater"},
	{"Tab Organizer", "Group and sort open tabs", "taborganizer"},
	{"Focus Reader", "Distraction-free reading", "focusreader"},
	{"Session Keeper", "Restore your tab sessions", "sessionkeeper"},
	{"Link Collector", "Collect links while browsing", "linkcollector"},
	{"Text Highlighter", "Highlight text on web pages", "highlighter"},
	{"Clean Print", "Print pages without clutter", "cleanprint"},
	{"Night Reader", "Comfortable reading at night", "nightreader"},
	{"Page Timer", "See how long you spend on a page", "pagetimer"},
	{"Window Manager Helper", "Manage browser windows", "windowhelper"},
	{"Clip Notes", "Clip text into notes", "clipnotes"},
	{"Tab Suspender Lite", "Save memory with idle tabs", "tabsuspender"},
	{"Article Mode", "Simplified article view", "articlemode"},
	{"History Cleaner", "Tidy up your browsing history", "historycleaner"},
	{"Startpage Helper", "Open your favourite pages", "startpage"},
}

// FromPool reports whether name is one of the pool names (public, so a weaker disguise than a
// name of one's own).
func FromPool(name string) bool {
	for _, n := range names {
		if n.name == name {
			return true
		}
	}
	return false
}

var hostPrefixes = []string{"com", "org", "net", "io", "app", "dev"}

var hostSuffixes = []string{"host", "native", "bridge", "helper", "connector", "app"}
