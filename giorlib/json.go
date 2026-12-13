package giorlib

import (
	"encoding/json"
	"errors"
	"io"
	"strings"

	"github.com/ethanhamilthon/gior/giorlib/internal/lua"
)

func decodeJSON(text string) (any, error) {
	d := json.NewDecoder(strings.NewReader(text))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return nil, err
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, errors.New("unexpected trailing JSON data")
	}
	return jsonValue(v, 0)
}

// Keep nesting within the Lua bridge stack budget and preserve integer precision.
func jsonValue(v any, depth int) (any, error) {
	switch x := v.(type) {
	case nil:
		return lua.Null{}, nil
	case json.Number:
		if !strings.ContainsAny(string(x), ".eE") {
			return x.Int64()
		}
		return x.Float64()
	case []any:
		if depth > 32 {
			return nil, errors.New("JSON nesting too deep")
		}
		for i, item := range x {
			val, err := jsonValue(item, depth+1)
			if err != nil {
				return nil, err
			}
			x[i] = val
		}
	case map[string]any:
		if depth > 32 {
			return nil, errors.New("JSON nesting too deep")
		}
		for k, item := range x {
			val, err := jsonValue(item, depth+1)
			if err != nil {
				return nil, err
			}
			x[k] = val
		}
	}
	return v, nil
}
