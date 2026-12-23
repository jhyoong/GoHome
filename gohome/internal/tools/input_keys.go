package tools

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// CheckKeys returns an error for input of the tool name that an approval
// prompt and the tool could read differently: a top-level key that is a
// property of the tool only when case is ignored, or a property given twice.
// A tool decodes into a struct, where encoding/json ignores the case of keys
// and a later null keeps the earlier value. A prompt looks up the exact key.
// Keys that match no property are left alone, and so is input that is not an
// object, which the tool refuses.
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

	// The keys are read one by one, because a map drops a repeated key.
	dec := json.NewDecoder(bytes.NewReader(input))
	if start, err := dec.Token(); err != nil || start != json.Delim('{') {
		return nil
	}
	seen := map[string]bool{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil // not valid JSON: the tool refuses it
		}
		key, _ := tok.(string)
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil
		}
		for prop := range schema.Properties {
			// EqualFold folds like encoding/json, also for letters such as ſ.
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
