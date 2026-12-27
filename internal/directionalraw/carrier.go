package directionalraw

import (
	json "encoding/json"
	errors "errors"
)

// ValueEnd is a zero-copy JSON token locator. It validates syntax but never
// decodes a RawMessage; indices are offsets into the original retained backing.
func ValueEnd(raw []byte, start int) (int, error) {
	i := start
	if i >= len(raw) {
		return 0, errors.New("missing value")
	}
	inString, escape := false, false
	depth := 0
	for ; i < len(raw); i++ {
		c := raw[i]
		if inString {
			if escape {
				escape = false
			} else if c == '\\' {
				escape = true
			} else if c == '"' {
				inString = false
				if depth == 0 {
					i++
					break
				}
			}
			continue
		}
		if c == '"' {
			inString = true
			continue
		}
		if c == '{' || c == '[' {
			depth++
			continue
		}
		if c == '}' || c == ']' {
			if depth == 0 {
				break
			}
			depth--
			if depth == 0 {
				i++
				break
			}
			continue
		}
		if depth == 0 && (c == ',' || c == ' ' || c == '\n' || c == '\r' || c == '\t') {
			break
		}
	}
	if i <= start || !json.Valid(raw[start:i]) {
		return 0, errors.New("invalid JSON value")
	}
	return i, nil
}

func skip(raw []byte, i int) int {
	for i < len(raw) && (raw[i] == ' ' || raw[i] == '\n' || raw[i] == '\r' || raw[i] == '\t') {
		i++
	}
	return i
}

func Elements(raw []byte) ([][2]int, error) {
	i := skip(raw, 0)
	if i >= len(raw) || raw[i] != '[' {
		return nil, errors.New("not array")
	}
	i++
	var out [][2]int
	for {
		i = skip(raw, i)
		if i < len(raw) && raw[i] == ']' {
			if skip(raw, i+1) != len(raw) {
				return nil, errors.New("trailing array")
			}
			return out, nil
		}
		start := i
		end, err := ValueEnd(raw, i)
		if err != nil {
			return nil, err
		}
		out = append(out, [2]int{start, end})
		i = skip(raw, end)
		if i >= len(raw) {
			return nil, errors.New("missing array end")
		}
		if raw[i] == ']' {
			continue
		}
		if raw[i] != ',' {
			return nil, errors.New("missing comma")
		}
		i++
		if skip(raw, i) < len(raw) && raw[skip(raw, i)] == ']' {
			return nil, errors.New("trailing comma")
		}
	}
}

func Fields(raw []byte) (map[string][]byte, error) {
	i := skip(raw, 0)
	if i >= len(raw) || raw[i] != '{' {
		return nil, errors.New("not object")
	}
	i++
	out := make(map[string][]byte)
	for {
		i = skip(raw, i)
		if i < len(raw) && raw[i] == '}' {
			if skip(raw, i+1) != len(raw) {
				return nil, errors.New("trailing object")
			}
			return out, nil
		}
		end, err := ValueEnd(raw, i)
		if err != nil {
			return nil, err
		}
		var key string
		if json.Unmarshal(raw[i:end], &key) != nil {
			return nil, errors.New("invalid key")
		}
		if _, ok := out[key]; ok {
			return nil, errors.New("duplicate key")
		}
		i = skip(raw, end)
		if i >= len(raw) || raw[i] != ':' {
			return nil, errors.New("missing colon")
		}
		i = skip(raw, i+1)
		end, err = ValueEnd(raw, i)
		if err != nil {
			return nil, err
		}
		out[key] = raw[i:end:end]
		i = skip(raw, end)
		if i >= len(raw) {
			return nil, errors.New("missing object end")
		}
		if raw[i] == '}' {
			continue
		}
		if raw[i] != ',' {
			return nil, errors.New("missing comma")
		}
		i++
	}
}
