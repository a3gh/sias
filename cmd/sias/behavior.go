package main

import (
	"errors"
	"fmt"

	"sias/internal/behavior"
)

// cmdBehavior: sias behavior – the behaviour values of this installation (roadmap step 5).
func cmdBehavior(args []string) error {
	asJSON, args := jsonFlag(args)
	if len(args) > 0 {
		return errors.New("Aufruf: sias behavior [-json]")
	}
	own := behavior.Own()
	vals := behavior.Values(behavior.Get())
	if asJSON {
		return printJSON(struct {
			Own    bool             `json:"own"` // drawn for this installation (own identity.json)
			Values []behavior.Value `json:"values"`
		}{own, vals})
	}
	if own {
		fmt.Println("Verhaltenswerte dieser Installation (aus identity.json abgeleitet, fest):")
	} else {
		fmt.Println("Verhaltenswerte: Standard (Installation ohne eigene identity.json – bleibt so, damit sich ihr Verhalten nicht ändert)")
	}
	for _, v := range vals {
		d := ""
		if v.Value != v.Default {
			d = fmt.Sprintf("%+5.0f %%", (v.Value/v.Default-1)*100)
		}
		fmt.Printf("  %-22s %10.4g  Standard %10.4g  %s\n", v.Name, v.Value, v.Default, d)
	}
	return nil
}
