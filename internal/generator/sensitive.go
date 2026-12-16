package generator

import (
	"sort"

	"github.com/BurntSushi/toml"
)

// SensitiveHit: a sensitive topic (sensitive.toml) and your keywords that point to it.
type SensitiveHit struct {
	Topic    string   `json:"topic"`    // key in sensitive.toml, e.g. "religion"
	Label    string   `json:"label"`    // shown to the user
	Keywords []string `json:"keywords"` // your keywords
	Warning  string   `json:"warning"`  // the text the user has to confirm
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
func Sensitive(keywords []string) []SensitiveHit {
	var out []SensitiveHit
	for name, t := range sensitiveTopics {
		var kws []string
		for _, kw := range keywords {
			if words := fields(kw); len(words) > 0 && matchVocab(words, t.Words, func(string) bool { return true }) {
				kws = append(kws, kw)
			}
		}
		if len(kws) > 0 {
			out = append(out, SensitiveHit{Topic: name, Label: t.Label, Keywords: kws, Warning: SensitiveWarning(t.Label)})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Topic < out[j].Topic })
	return out
}
