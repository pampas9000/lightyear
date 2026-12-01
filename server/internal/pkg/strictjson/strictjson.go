// Package strictjson decodes JSON the way serde does with
// deny_unknown_fields, so the Go mirrors of the Rust contract types accept
// exactly the input the Rust side accepts.
//
// encoding/json alone is not enough: it matches keys to struct tags without
// regard to case ({"FORMAT": …} fills Format), lets a later duplicate key win,
// and treats null for a non-pointer field as "leave the zero value", which
// silently drops the value instead of rejecting it.
package strictjson

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
)

var unmarshaler = reflect.TypeFor[json.Unmarshaler]()

// Decode checks raw against the type of dst and then decodes it with unknown
// fields disallowed. In every JSON object that maps to a struct, nested ones
// and those in arrays included:
//
//   - a key must equal a field's JSON name exactly (case-sensitive);
//   - a key may appear only once;
//   - null is allowed only for pointer, slice, map and interface fields,
//     where it means "absent". A field with a default must not be null.
//
// One value of JSON is allowed; trailing data is an error. Errors name the
// field by its path, such as resize.fit.
func Decode(raw []byte, dst any) error {
	if err := check(raw, reflect.TypeOf(dst).Elem(), ""); err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return err
	}
	if err := d.Decode(new(any)); !errors.Is(err, io.EOF) {
		return errors.New("unexpected trailing JSON")
	}
	return nil
}

// check walks raw as type t. JSON that does not fit t (not an object where a
// struct is expected, broken syntax) is left to the decoder to report.
func check(raw []byte, t reflect.Type, path string) error {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if reflect.PointerTo(t).Implements(unmarshaler) {
		return nil // the type decodes itself
	}
	switch t.Kind() {
	case reflect.Struct:
		return checkObject(raw, t, path)
	case reflect.Slice, reflect.Array:
		var items []json.RawMessage
		if json.Unmarshal(raw, &items) != nil {
			return nil
		}
		for i, item := range items {
			if isNull(item) {
				continue
			}
			if err := check(item, t.Elem(), fmt.Sprintf("%s[%d].", strings.TrimSuffix(path, "."), i)); err != nil {
				return err
			}
		}
	}
	return nil
}

func checkObject(raw []byte, t reflect.Type, path string) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return nil
	}
	fields := jsonFields(t)
	seen := make(map[string]bool, len(fields))
	for d.More() {
		tok, err := d.Token()
		if err != nil {
			return nil
		}
		key, _ := tok.(string)
		var value json.RawMessage
		if err := d.Decode(&value); err != nil {
			return nil
		}
		name := path + key
		if seen[key] {
			return fmt.Errorf("duplicate field %q", name)
		}
		seen[key] = true
		field, ok := fields[key]
		if !ok {
			return fmt.Errorf("unknown field %q", name)
		}
		if isNull(value) {
			if !nullable(field.Type) {
				return fmt.Errorf("%s cannot be null", name)
			}
			continue
		}
		if err := check(value, field.Type, name+"."); err != nil {
			return err
		}
	}
	return nil
}

// jsonFields maps the exact JSON names of t's exported fields to the fields.
func jsonFields(t reflect.Type) map[string]reflect.StructField {
	out := make(map[string]reflect.StructField, t.NumField())
	for f := range t.Fields() {
		if !f.IsExported() {
			continue
		}
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		switch name {
		case "-":
			continue
		case "":
			name = f.Name
		}
		out[name] = f
	}
	return out
}

func nullable(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Map, reflect.Interface:
		return true
	}
	return false
}

func isNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}
