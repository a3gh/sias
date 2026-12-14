package main

import (
	"errors"
	"flag"
	"fmt"
	"sias/internal/config"
)

// cmdConfig shows and changes the configuration file. Every function is reachable without an
// editor, and -json gives programs (a later graphical interface) the same view without
// parsing text. Exit code 1 if the file is broken or a value is refused.
func cmdConfig(args []string) error {
	fs := flag.NewFlagSet("config", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "maschinenlesbar ausgeben (Werte, Standardwerte, Herkunft)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	rest := fs.Args()
	sub := ""
	if len(rest) > 0 {
		sub, rest = rest[0], rest[1:]
	}
	switch sub {
	case "":
		l, err := config.Load()
		r := config.Describe(l, err)
		if *asJSON {
			b, jerr := r.JSON()
			if jerr != nil {
				return jerr
			}
			fmt.Println(string(b))
			return err
		}
		printConfig(r)
		return err
	case "check":
		l, err := config.Load()
		if err != nil {
			return err
		}
		if !l.Exists {
			fmt.Println("Keine Konfigurationsdatei, es gelten die Standardwerte:", l.Path)
			return nil
		}
		fmt.Println("Konfiguration in Ordnung:", l.Path)
		return nil
	case "set":
		if len(rest) != 2 {
			return errors.New("Aufruf: sias config set <schlüssel> <wert>, z. B. sias config set budget.day_mb 5000")
		}
		if err := config.Set(rest[0], rest[1]); err != nil {
			return err
		}
		return reportKey(rest[0], *asJSON)
	case "unset":
		if len(rest) != 1 {
			return errors.New("Aufruf: sias config unset <schlüssel>")
		}
		if err := config.Unset(rest[0]); err != nil {
			return err
		}
		return reportKey(rest[0], *asJSON)
	case "reset":
		bak, err := config.Reset()
		if err != nil {
			return err
		}
		if bak == "" {
			fmt.Println("Keine Konfigurationsdatei, es gelten schon die Standardwerte.")
		} else {
			fmt.Println("Konfiguration zurückgesetzt, alte Datei gesichert:", bak)
		}
		return nil
	case "template":
		fmt.Print(config.Template())
		return nil
	case "path":
		p, err := config.Path()
		if err != nil {
			return err
		}
		fmt.Println(p)
		return nil
	}
	return fmt.Errorf("unbekannt: sias config %s (erlaubt: check, set, unset, reset, template, path)", sub)
}

// reportKey prints the effective value of one key after a change.
func reportKey(name string, asJSON bool) error {
	l, err := config.Load()
	r := config.Describe(l, err)
	for _, e := range r.Entries {
		if e.Key != name {
			continue
		}
		if asJSON {
			r.Entries = []config.Entry{e}
			b, jerr := r.JSON()
			if jerr != nil {
				return jerr
			}
			fmt.Println(string(b))
		} else {
			fmt.Printf("%s = %s (%s)\n", e.Key, show(e.Value), originText(e))
		}
	}
	return err
}

func printConfig(r config.Report) {
	switch {
	case r.Error != "":
		fmt.Println("Datei:", r.Path, "(fehlerhaft, der Dienst startet keine Sitzungen)")
	case r.Exists:
		fmt.Println("Datei:", r.Path)
	default:
		fmt.Println("Datei:", r.Path, "(gibt es nicht, es gelten die Standardwerte)")
	}
	for _, e := range r.Entries {
		v := "?"
		if r.Error == "" {
			v = show(e.Value)
		}
		fmt.Printf("  %-22s %-14s %s\n", e.Key, v, originText(e))
		fmt.Printf("  %-22s %s\n", "", e.Description)
	}
	fmt.Println("Ändern: sias config set <schlüssel> <wert> · zurücksetzen: sias config unset <schlüssel>")
}

func show(v any) string {
	if s, ok := v.(string); ok {
		if s == "" {
			return "(automatisch)"
		}
		return fmt.Sprintf("%q", s)
	}
	return fmt.Sprint(v)
}

func originText(e config.Entry) string {
	switch e.Origin {
	case config.FromFile:
		return "aus der Datei"
	case config.FromEnv:
		return "aus $" + e.Env
	case config.FromState:
		return "aus state.json (alter Ort)"
	}
	return "Standard"
}
