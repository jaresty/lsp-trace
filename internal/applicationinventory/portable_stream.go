package applicationinventory

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"sort"
	"strings"
	"unicode/utf8"
)

// The corrected catalog and its typed projection remain global. Only the final
// encoding, transfer and readback are streamed. The closed projection contains
// bounded scalar strings; raw mixed traces are already canonical JSON.
const portableWindow = 32 << 10

// Fixture-only bound; not a production admission limit.
const ordinaryV1FixtureRawMax = 4 << 10

// Two projection/encoding passes and fixed staging, hashing and readback buffers.
func streamProjectionQuote(upper int) uint64 { return 8*uint64(upper) + 4*portableWindow }

type streamEntries func(func(string, any) error) error

type portableStream struct {
	ctx        context.Context
	model      any
	upper      int
	bytes      int
	digest     string
	rawMax     int
	ordinaryV1 bool
}
type streamWriter struct {
	ctx           context.Context
	w             *bufio.Writer
	left          int
	rawMax, upper int
	ordinaryV1    bool
}

func (s *streamWriter) put(p []byte) error {
	if len(p) > s.left {
		fmt.Printf("aggregate refusal: chunk=%d remaining=%d\n", len(p), s.left)
		return ErrDurableInventory
	}
	for len(p) > 0 {
		if e := s.ctx.Err(); e != nil {
			return e
		}
		n := min(len(p), portableWindow)
		if _, e := s.w.Write(p[:n]); e != nil {
			return e
		}
		s.left -= n
		p = p[n:]
	}
	return nil
}
func (s *streamWriter) emit(v reflect.Value) error {
	if v.Type() == reflect.TypeOf(json.RawMessage{}) {
		if v.IsNil() {
			return s.put([]byte("null"))
		}
		raw := v.Bytes()
		if !s.ordinaryV1 {
			return s.put(raw)
		}
		limit := s.rawMax
		if limit == 0 {
			limit = ordinaryV1FixtureRawMax
		}
		if len(raw) > limit {
			fmt.Printf("trace refusal: raw=%d limit=%d remaining=%d\n", len(raw), limit, s.left)
			return fmt.Errorf("%w: ordinary-v1 raw message exceeds fixture byte bound", ErrDurableInventory)
		}
		// In the dense arm, one marshal temporary is bounded by the prepaid aggregate.
		if s.rawMax != 0 && (s.rawMax < 0 || len(raw) > s.upper/6) {
			return fmt.Errorf("%w: raw JSON expansion exceeds prepaid upper", ErrDurableInventory)
		}
		encoded, err := json.Marshal(json.RawMessage(raw))
		if err != nil {
			return fmt.Errorf("%w: ordinary-v1 invalid raw message: %v", ErrDurableInventory, err)
		}
		return s.put(encoded)
	}
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return s.put([]byte("null"))
		}
		return s.emit(v.Elem())
	}
	first := true
	sep := func() error {
		if first {
			first = false
			return nil
		}
		return s.put([]byte(","))
	}
	field := func(k string, v reflect.Value) error {
		if e := sep(); e != nil {
			return e
		}
		p, e := json.Marshal(k)
		if e != nil {
			return e
		}
		if e = s.put(p); e != nil {
			return e
		}
		if e = s.put([]byte(":")); e != nil {
			return e
		}
		return s.emit(v)
	}
	if v.Type() == reflect.TypeOf(streamEntries(nil)) {
		if e := s.put([]byte("{")); e != nil {
			return e
		}
		fn := v.Interface().(streamEntries)
		if e := fn(func(k string, x any) error { return field(k, reflect.ValueOf(x)) }); e != nil {
			return e
		}
		return s.put([]byte("}"))
	}
	switch v.Kind() {
	case reflect.Struct:
		if e := s.put([]byte("{")); e != nil {
			return e
		}
		for _, f := range reflect.VisibleFields(v.Type()) {
			if f.Anonymous || !f.IsExported() {
				continue
			}
			x := v.FieldByIndex(f.Index)
			name, opt, _ := strings.Cut(f.Tag.Get("json"), ",")
			if name == "-" {
				continue
			}
			if name == "" {
				name = f.Name
			}
			if opt == "omitempty" && (x.IsZero() || ((x.Kind() == reflect.Slice || x.Kind() == reflect.Map) && x.Len() == 0)) {
				continue
			}
			if e := field(name, x); e != nil {
				return e
			}
		}
		return s.put([]byte("}"))
	case reflect.Map:
		if v.IsNil() {
			return s.put([]byte("null"))
		}
		if v.Type().Key().Kind() != reflect.String {
			return ErrDurableInventory
		}
		if e := s.put([]byte("{")); e != nil {
			return e
		}
		keys := v.MapKeys()
		sort.Slice(keys, func(i, j int) bool { return keys[i].String() < keys[j].String() })
		for _, k := range keys {
			if e := field(k.String(), v.MapIndex(k)); e != nil {
				return e
			}
		}
		return s.put([]byte("}"))
	case reflect.Slice:
		if v.IsNil() {
			return s.put([]byte("null"))
		}
		if e := s.put([]byte("[")); e != nil {
			return e
		}
		for i := 0; i < v.Len(); i++ {
			if e := sep(); e != nil {
				return e
			}
			if e := s.emit(v.Index(i)); e != nil {
				return e
			}
		}
		return s.put([]byte("]"))
	case reflect.String:
		// Escape independent rune-aligned segments. Even a long admitted scalar
		// does not turn json.Marshal into an artifact-sized temporary buffer.
		str := v.String()
		if e := s.put([]byte(`"`)); e != nil {
			return e
		}
		for len(str) > 0 {
			n := min(2048, len(str))
			if n < len(str) {
				for n > 0 && !utf8.RuneStart(str[n]) {
					n--
				}
				if n == 0 {
					n = 2048
				}
			}
			p, e := json.Marshal(str[:n])
			if e != nil {
				return e
			}
			if e = s.put(p[1 : len(p)-1]); e != nil {
				return e
			}
			str = str[n:]
		}
		return s.put([]byte(`"`))
	case reflect.Bool, reflect.Int, reflect.Int64, reflect.Uint, reflect.Uint32, reflect.Uint64:
		p, e := json.Marshal(v.Interface())
		if e != nil {
			return e
		}
		return s.put(p)
	default:
		return ErrDurableInventory
	}
}
func (s *portableStream) pass(ctx context.Context, dst io.Writer) (int, string, error) {
	h := sha256.New()
	w := streamWriter{ctx: ctx, w: bufio.NewWriterSize(io.MultiWriter(dst, h), portableWindow), left: s.upper, rawMax: s.rawMax, upper: s.upper, ordinaryV1: s.ordinaryV1}
	if e := w.emit(reflect.ValueOf(s.model)); e != nil {
		return 0, "", e
	}
	if e := w.w.Flush(); e != nil {
		return 0, "", e
	}
	return s.upper - w.left, fmt.Sprintf("sha256:%x", h.Sum(nil)), ctx.Err()
}
