package generator

import (
	"sort"

	"github.com/BurntSushi/toml"
)

// SensitiveHit: a sensitive topic (sensitive.toml) and your keywords that point to it.
type SensitiveHit struct {
	Topic    string   `json:"topic"`           // key in sensitive.toml, e.g. "religion"
	Label    string   `json:"label"`           // shown to the user
	Keywords []string `json:"keywords"`        // your keywords
	Pages    []string `json:"pages,omitempty"` // start pages whose host or path names the topic
	Warning  string   `json:"warning"`         // the text the user has to confirm
}

type sensitiveTopic struct {
	Label string   `toml:"label"`
	Words []string `toml:"words"`
}

// sensitiveTopics: topic → label and words from sensitive.toml (language data, not code).
var sensitiveTopics = func() map[string]sensitiveTopic {
	var f struct {
		Topics map[string]sensitiveTopic `toml:"topics"`
	}
	if _, err := toml.Decode(sensitiveTOML, &f); err != nil {
		panic("sensitive.toml: " + err.Error())
	}
	return f.Topics
}()

// SensitiveWarning: the warning of PERSONA-GENERATOR.md 5 for one topic.
func SensitiveWarning(label string) string {
	return "Diese Persona besucht Seiten zu " + label + ". In manchen Ländern kann das dich gefährden statt dich zu tarnen."
}

// Sensitive: the sensitive topics your keywords touch, sorted by topic. Nothing is blocked – the
// draft only shows the warning and accepting needs your explicit confirmation.
func Sensitive(keywords []string) []SensitiveHit { return SensitiveDraft(keywords, nil) }

// SensitiveDraft also checks the start pages of a draft by host and path ("islamportal.de",
// "…/forum/kirchenmusik"): the search harvest can bring such pages for a harmless keyword. The
// pages of the catalogue and of regions.toml raise no warning (TestSensitiveCatalog).
func SensitiveDraft(keywords, pages []string) []SensitiveHit {
	var out []SensitiveHit
	hit := func(t sensitiveTopic, s string) bool {
		words := fields(s)
		return len(words) > 0 && matchVocab(words, t.Words, func(string) bool { return true })
	}
	for name, t := range sensitiveTopics {
		kws, ps := []string{}, []string(nil) // keywords always a list (JSON)
		for _, kw := range keywords {
			if hit(t, kw) {
				kws = append(kws, kw)
			}
		}
		for _, pg := range pages {
			if hit(t, pg) {
				ps = append(ps, pg)
			}
		}
		if len(kws) > 0 || len(ps) > 0 {
			out = append(out, SensitiveHit{Topic: name, Label: t.Label, Keywords: kws, Pages: ps, Warning: SensitiveWarning(t.Label)})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Topic < out[j].Topic })
	return out
}
