// Package compat reads JSON and TOML whose keys may still carry the old (German) names.
//
// Struct fields name their former keys in an `alias` tag, e.g.
//
//	Session bool `json:"session" alias:"sitzung"`
//
// Before decoding, the raw tree is walked along the target type: keys of struct-like objects
// that match an alias are renamed to the current name. Keys of map fields are data (hosts,
// dates, topics) and are never touched. Writing always uses the current names.
package compat

import (
	"bytes"
	"encoding"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/BurntSushi/toml"
)

// UnmarshalJSON is json.Unmarshal that also accepts the alias keys of v's type.
func UnmarshalJSON(b []byte, v any) error {
	var raw any
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	if err := dec.Decode(&raw); err != nil {
		// let encoding/json report the error in its usual form
		return json.Unmarshal(b, v)
	}
	changed, err := rename(reflect.TypeOf(v), raw, jsonName)
	if err != nil {
		return err
	}
	if !changed {
		return json.Unmarshal(b, v)
	}
	nb, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	return json.Unmarshal(nb, v)
}

// DecodeTOML is toml.Decode that also accepts the alias keys of v's type. A file that sets
// both the old and the new key of one field is an error.
func DecodeTOML(data string, v any) (toml.MetaData, error) {
	var raw map[string]any
	if _, err := toml.Decode(data, &raw); err != nil {
		return toml.Decode(data, v) // same error, reported against v
	}
	changed, err := rename(reflect.TypeOf(v), raw, tomlName)
	if err != nil {
		return toml.MetaData{}, err
	}
	if !changed {
		return toml.Decode(data, v)
	}
	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(raw); err != nil {
		return toml.MetaData{}, err
	}
	return toml.Decode(buf.String(), v)
}

func jsonName(f reflect.StructField) (string, bool) {
	tag := f.Tag.Get("json")
	if tag == "-" {
		return "", false
	}
	if n, _, _ := strings.Cut(tag, ","); n != "" {
		return n, true
	}
	return f.Name, true
}

func tomlName(f reflect.StructField) (string, bool) {
	tag := f.Tag.Get("toml")
	if tag == "-" {
		return "", false
	}
	if n, _, _ := strings.Cut(tag, ","); n != "" {
		return n, true
	}
	return f.Name, true
}

var (
	jsonUnmarshaler = reflect.TypeOf((*json.Unmarshaler)(nil)).Elem()
	textUnmarshaler = reflect.TypeOf((*encoding.TextUnmarshaler)(nil)).Elem()
	tomlUnmarshaler = reflect.TypeOf((*toml.Unmarshaler)(nil)).Elem()
)

// custom: the type decodes itself (time.Time, drive.Timing); it resolves its own aliases.
func custom(t reflect.Type) bool {
	pt := reflect.PointerTo(t)
	return pt.Implements(jsonUnmarshaler) || pt.Implements(textUnmarshaler) || pt.Implements(tomlUnmarshaler)
}

type field struct {
	name    string
	aliases []string
	typ     reflect.Type
}

// fields lists the decodable fields of struct type t, with embedded structs flattened.
func fields(t reflect.Type, name func(reflect.StructField) (string, bool)) []field {
	var out []field
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		ft := f.Type
		for ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		if f.Anonymous && ft.Kind() == reflect.Struct && f.Tag.Get("json") == "" && f.Tag.Get("toml") == "" {
			out = append(out, fields(ft, name)...)
			continue
		}
		if !f.IsExported() {
			continue
		}
		n, ok := name(f)
		if !ok {
			continue
		}
		var al []string
		if a := f.Tag.Get("alias"); a != "" {
			al = strings.Split(a, ",")
		}
		out = append(out, field{n, al, f.Type})
	}
	return out
}

// rename walks node along type t and renames alias keys in place. It reports whether
// anything changed.
func rename(t reflect.Type, node any, name func(reflect.StructField) (string, bool)) (bool, error) {
	if t == nil || node == nil {
		return false, nil
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if custom(t) {
		return false, nil
	}
	changed := false
	switch t.Kind() {
	case reflect.Struct:
		obj, ok := node.(map[string]any)
		if !ok {
			return false, nil
		}
		for _, f := range fields(t, name) {
			for _, a := range f.aliases {
				v, has := obj[a]
				if !has {
					continue
				}
				if _, both := obj[f.name]; both {
					return false, fmt.Errorf("%q und %q meinen dasselbe Feld – nur einen der beiden Namen verwenden", a, f.name)
				}
				obj[f.name] = v
				delete(obj, a)
				changed = true
			}
			if v, has := obj[f.name]; has {
				c, err := rename(f.typ, v, name)
				if err != nil {
					return false, err
				}
				changed = changed || c
			}
		}
	case reflect.Map:
		obj, ok := node.(map[string]any)
		if !ok {
			return false, nil
		}
		for _, v := range obj {
			c, err := rename(t.Elem(), v, name)
			if err != nil {
				return false, err
			}
			changed = changed || c
		}
	case reflect.Slice, reflect.Array:
		switch arr := node.(type) {
		case []any:
			for _, v := range arr {
				c, err := rename(t.Elem(), v, name)
				if err != nil {
					return false, err
				}
				changed = changed || c
			}
		case []map[string]any: // TOML arrays of tables
			for _, v := range arr {
				c, err := rename(t.Elem(), v, name)
				if err != nil {
					return false, err
				}
				changed = changed || c
			}
		}
	}
	return changed, nil
}

// TOMLUsesAliases reports whether data still uses old key names for type v.
func TOMLUsesAliases(data string, v any) (bool, error) {
	var raw map[string]any
	if _, err := toml.Decode(data, &raw); err != nil {
		return false, err
	}
	return rename(reflect.TypeOf(v), raw, tomlName)
}
