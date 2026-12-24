package tools

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

func (r *Registry) CheckKeys(name string, input json.RawMessage) error {
	t, ok := r.Get(name)
	if !ok {
		return nil
	}
	var schema struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(t.InputSchema(), &schema); err != nil {
		return fmt.Errorf("input schema of %s: %w", name, err)
	}

	dec := json.NewDecoder(bytes.NewReader(input))
	if start, err := dec.Token(); err != nil || start != json.Delim('{') {
		return nil
	}
	seen := map[string]bool{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil
		}
		key, _ := tok.(string)
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil
		}
		for prop := range schema.Properties {
			switch {
			case !strings.EqualFold(key, prop):
			case key != prop:
				return fmt.Errorf("the key %q must be written %q", key, prop)
			case seen[key]:
				return fmt.Errorf("the key %q is given more than once", key)
			default:
				seen[key] = true
			}
		}
	}
	return nil
}
