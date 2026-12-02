// Copyright (c) HashiCorp, Inc.

package internalstate

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
)

// encodeJSONStringFields returns val with every object entry named in fields
// (at any nesting level) replaced by its canonical JSON text. Containers are
// copied, so the caller's record is left untouched.
func encodeJSONStringFields(key string, val any, fields []string) any {
	if contains(fields, key) {
		return canonicalJSON(val)
	}
	switch v := val.(type) {
	case Record:
		return encodeJSONStringFieldsInMap(v, fields)
	case map[string]any:
		return encodeJSONStringFieldsInMap(v, fields)
	case []Record:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = encodeJSONStringFieldsInMap(item, fields)
		}
		return out
	case []map[string]any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = encodeJSONStringFieldsInMap(item, fields)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = encodeJSONStringFields("", item, fields)
		}
		return out
	}
	return val
}

func encodeJSONStringFieldsInMap(m map[string]any, fields []string) map[string]any {
	if m == nil {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = encodeJSONStringFields(k, v, fields)
	}
	return out
}

// canonicalJSON encodes val as JSON with object keys sorted, so the same
// content always yields the same string regardless of API key order. Strings
// that already hold JSON are re-encoded the same way; other strings, nil and
// attr.Value pass through unchanged.
func canonicalJSON(val any) any {
	if val == nil {
		return nil
	}
	if _, ok := val.(attr.Value); ok {
		return val
	}
	if s, ok := val.(string); ok {
		dec := json.NewDecoder(strings.NewReader(s))
		dec.UseNumber()
		var parsed any
		if err := dec.Decode(&parsed); err != nil || dec.More() {
			return s
		}
		val = parsed
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(val); err != nil {
		return val
	}
	return strings.TrimSuffix(buf.String(), "\n")
}
