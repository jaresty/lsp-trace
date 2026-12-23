package graphprovenance

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"

	"lsp-trace/internal/strictjson"
)

// Required-field checking is recursive and case-exact. Go's ordinary decoder
// alone accepts missing required zero-valued fields and case-folded field names.
func decodeNativeRecord(raw []byte, out *NativeRecord) error {
	if err := strictjson.RejectDuplicates(raw); err != nil {
		return err
	}
	if err := checkNativeShape(raw, reflect.TypeFor[NativeRecord]()); err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(out); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("trailing native JSON")
	}
	return nil
}

var nativeRawType = reflect.TypeFor[json.RawMessage]()

func checkNativeShape(raw json.RawMessage, t reflect.Type) error {
	if t == nativeRawType {
		return nil
	}
	if t.Kind() == reflect.Pointer {
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			return nil
		}
		return checkNativeShape(raw, t.Elem())
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		if t.Kind() == reflect.Slice || t.Kind() == reflect.Map {
			return nil
		}
		return errors.New("null required native value")
	}
	switch t.Kind() {
	case reflect.Struct:
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			return err
		}
		allowed := map[string]bool{}
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			if !f.IsExported() {
				continue
			}
			tag := strings.Split(f.Tag.Get("json"), ",")
			name := tag[0]
			if name == "-" {
				continue
			}
			if name == "" {
				name = f.Name
			}
			allowed[name] = true
			value, present := fields[name]
			optional := false
			for _, option := range tag[1:] {
				optional = optional || option == "omitempty"
			}
			if !present {
				if optional {
					continue
				}
				return fmt.Errorf("missing native field %s", name)
			}
			if err := checkNativeShape(value, f.Type); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		}
		for name := range fields {
			if !allowed[name] {
				return fmt.Errorf("unknown native field %s", name)
			}
		}
	case reflect.Slice, reflect.Array:
		if t.Elem().Kind() == reflect.Uint8 {
			return nil
		}
		var values []json.RawMessage
		if err := json.Unmarshal(raw, &values); err != nil {
			return err
		}
		for _, value := range values {
			if err := checkNativeShape(value, t.Elem()); err != nil {
				return err
			}
		}
	}
	return nil
}
