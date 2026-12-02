// Copyright (c) HashiCorp, Inc.

package internalstate

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCanonicalJSON_SortsKeysRegardlessOfInputOrder(t *testing.T) {
	a := canonicalJSON(`{"b": 1, "a": {"y": [3, 1], "x": "<v>"}}`)
	b := canonicalJSON(`{"a": {"x": "<v>", "y": [3, 1]}, "b": 1}`)
	c := canonicalJSON(map[string]any{"b": float64(1), "a": map[string]any{"y": []any{float64(3), float64(1)}, "x": "<v>"}})

	assert.Equal(t, `{"a":{"x":"<v>","y":[3,1]},"b":1}`, a)
	assert.Equal(t, a, b)
	assert.Equal(t, a, c)
}

func TestCanonicalJSON_ListOfLists(t *testing.T) {
	a := canonicalJSON(`[["t2", 2.0, {"z": 1, "a": 2}], ["t1", 1, []]]`)
	b := canonicalJSON([]any{
		[]any{"t2", float64(2), map[string]any{"a": float64(2), "z": float64(1)}},
		[]any{"t1", float64(1), []any{}},
	})

	assert.Equal(t, `[["t2",2.0,{"a":2,"z":1}],["t1",1,[]]]`, a, "rows and columns keep API order; object keys are sorted")
	assert.Equal(t, `[["t2",2,{"a":2,"z":1}],["t1",1,[]]]`, b)
}

func TestCanonicalJSON_PassThrough(t *testing.T) {
	assert.Nil(t, canonicalJSON(nil))
	assert.Equal(t, "plain text", canonicalJSON("plain text"))
	assert.Equal(t, `{"a":1} trailing`, canonicalJSON(`{"a":1} trailing`))
	assert.Equal(t, "12345678901234567890", canonicalJSON("12345678901234567890"), "numbers inside JSON strings must not lose precision")
	assert.Equal(t, "[]", canonicalJSON([]any{}))
}

func TestEncodeJSONStringFields_NestedAndDoesNotMutateInput(t *testing.T) {
	record := Record{
		"functions": []any{
			map[string]any{
				"value":    map[string]any{"span_id": "a", "attributes": map[string]any{"z": 1, "a": []any{"x"}}},
				"children": []any{map[string]any{"value": map[string]any{"span_id": "b"}}},
			},
		},
	}
	fields := []string{"children", "attributes"}

	got := encodeJSONStringFields("functions", record["functions"], fields).([]any)

	fn := got[0].(map[string]any)
	assert.Equal(t, `[{"value":{"span_id":"b"}}]`, fn["children"])
	assert.Equal(t, `{"a":["x"],"z":1}`, fn["value"].(map[string]any)["attributes"])
	assert.Equal(t, "a", fn["value"].(map[string]any)["span_id"])

	original := record["functions"].([]any)[0].(map[string]any)
	assert.IsType(t, []any{}, original["children"], "input record must not be modified")
	assert.IsType(t, map[string]any{}, original["value"].(map[string]any)["attributes"])
}

func TestEncodeJSONStringFields_TopLevelAndUnlistedFields(t *testing.T) {
	assert.Equal(t, `{"k":"v"}`, encodeJSONStringFields("config", map[string]any{"k": "v"}, []string{"config"}))
	assert.Equal(t, map[string]any{"k": "v"}, encodeJSONStringFields("other", map[string]any{"k": "v"}, []string{"config"}))
	assert.Nil(t, encodeJSONStringFields("config", nil, []string{"config"}))
}
