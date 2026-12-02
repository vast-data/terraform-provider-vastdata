// Copyright (c) HashiCorp, Inc.

package provider

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	is "github.com/vast-data/terraform-provider-vastdata/vastdata/internalstate"
)

// Trimmed GET /telemetries/metrics response from TERF-327.
const terf327MetricsResponse = `{
  "query": {"metric_names": ["dataengine.function.invocations"], "aggregation": "avg",
            "bucket_size_seconds": 60, "filters": {"pipeline": "tfsteady-otter"}},
  "results": [
    {"metric_name": "dataengine.function.invocations", "metric_type": "Counter",
     "groups": [{"statistics": {"total_points": 3, "raw_points_count": 3},
                 "prop_list": ["timestamp", "value", "count"],
                 "data": [["2026-12-01T12:17:00+00:00", 2.0, 1]]}]},
    {"metric_name": "dataengine.event.total", "metric_type": "Counter",
     "groups": [{"statistics": {"total_points": 0, "raw_points_count": 0},
                 "prop_list": ["timestamp", "value", "count"], "data": []}]}
  ]
}`

const terf327TraceTreeResponse = `{
  "root_trace": {"trace_id": "f94344d03a76e0dabf8ef3f5bc8d44ac", "status": "OK", "trace_type": "event"},
  "functions": [
    {"value": {"span_id": "zz-second-in-sort-order", "span_name": "first"}, "children": []},
    {"value": {"span_id": "aa-first-in-sort-order", "span_name": "second"}, "children": []}
  ]
}`

func readDatasourceForTest(t *testing.T, newManager DatasourceFactoryFn, body string) is.ResourceState {
	t.Helper()
	d := &Datasource{newManager: newManager}
	manager, err := d.ManagerWithSchemaOnly(context.Background())
	require.NoError(t, err)

	var record Record
	require.NoError(t, json.Unmarshal([]byte(body), &record))

	record = runTransformResponseRecord(manager, record)
	ts := manager.TfState()
	require.NoError(t, ts.FillFromRecord(record))
	return ts
}

func TestDeMetrics_KeepsAPIOrder(t *testing.T) {
	ts := readDatasourceForTest(t, (&DeMetrics{}).NewDatasourceManager, terf327MetricsResponse)

	_, isList := ts.Type("results").(types.ListType)
	require.True(t, isList, "results must be a List so API order is kept")

	results := is.ConvertAttrValueToRaw(ts.RawValues()["results"], ts.Type("results")).([]any)
	require.Len(t, results, 2)
	assert.Equal(t, "dataengine.function.invocations", results[0].(map[string]any)["metric_name"])
	assert.Equal(t, "dataengine.event.total", results[1].(map[string]any)["metric_name"])

	group := results[0].(map[string]any)["groups"].([]any)[0].(map[string]any)
	assert.Equal(t, []any{"timestamp", "value", "count"}, group["prop_list"])
}

func TestDeMetrics_DataIsJSONString(t *testing.T) {
	ts := readDatasourceForTest(t, (&DeMetrics{}).NewDatasourceManager, terf327MetricsResponse)

	resultType := ts.Type("results").(types.ListType).ElemType.(types.ObjectType)
	groupType := resultType.AttrTypes["groups"].(types.ListType).ElemType.(types.ObjectType)
	assert.Equal(t, types.StringType, groupType.AttrTypes["data"], "data rows must be a JSON string")

	results := is.ConvertAttrValueToRaw(ts.RawValues()["results"], ts.Type("results")).([]any)
	groupOf := func(i int) map[string]any {
		return results[i].(map[string]any)["groups"].([]any)[0].(map[string]any)
	}
	assert.Equal(t, `[["2026-12-01T12:17:00+00:00",2,1]]`, groupOf(0)["data"])
	assert.Equal(t, `[]`, groupOf(1)["data"])
}

func TestDeTraceTree_KeepsAPIOrder(t *testing.T) {
	ts := readDatasourceForTest(t, (&DeTraceTree{}).NewDatasourceManager, terf327TraceTreeResponse)

	_, isList := ts.Type("functions").(types.ListType)
	require.True(t, isList, "functions must be a List so API order is kept")

	functions := is.ConvertAttrValueToRaw(ts.RawValues()["functions"], ts.Type("functions")).([]any)
	require.Len(t, functions, 2)
	assert.Equal(t, "first", functions[0].(map[string]any)["value"].(map[string]any)["span_name"])
	assert.Equal(t, "second", functions[1].(map[string]any)["value"].(map[string]any)["span_name"])
}

func TestDeTraceTree_SpanAttributesIsJSONString(t *testing.T) {
	const body = `{"functions": [
	  {"value": {"span_id": "a", "attributes": {
	    "span_type": "batch", "event.ids": ["e1", "e2"], "http.status_code": 200, "ok": true, "empty": null}},
	   "children": []},
	  {"value": {"span_id": "b"}, "children": []}
	]}`
	ts := readDatasourceForTest(t, (&DeTraceTree{}).NewDatasourceManager, body)

	functionType := ts.Type("functions").(types.ListType).ElemType.(types.ObjectType)
	valueType := functionType.AttrTypes["value"].(types.ObjectType)
	assert.Equal(t, types.StringType, valueType.AttrTypes["attributes"], "attributes must be a JSON string")

	functions := is.ConvertAttrValueToRaw(ts.RawValues()["functions"], ts.Type("functions")).([]any)
	require.Len(t, functions, 2)
	assert.JSONEq(t,
		`{"span_type": "batch", "event.ids": ["e1", "e2"], "http.status_code": 200, "ok": true, "empty": null}`,
		functions[0].(map[string]any)["value"].(map[string]any)["attributes"].(string))
	assert.Nil(t, functions[1].(map[string]any)["value"].(map[string]any)["attributes"])
}

func TestDeTraceTree_JSONStringFieldsAreStableAcrossKeyOrder(t *testing.T) {
	read := func(body string) map[string]any {
		ts := readDatasourceForTest(t, (&DeTraceTree{}).NewDatasourceManager, body)
		functions := is.ConvertAttrValueToRaw(ts.RawValues()["functions"], ts.Type("functions")).([]any)
		return functions[0].(map[string]any)
	}
	a := read(`{"functions": [{"value": {"span_id": "a", "attributes": {"z": 1, "a": "x"}},
	  "children": [{"value": {"span_name": "c", "span_id": "b"}, "children": []}]}]}`)
	b := read(`{"functions": [{"children": [{"children": [], "value": {"span_id": "b", "span_name": "c"}}],
	  "value": {"attributes": {"a": "x", "z": 1}, "span_id": "a"}}]}`)

	assert.Equal(t, `[{"children":[],"value":{"span_id":"b","span_name":"c"}}]`, a["children"])
	assert.Equal(t, a["children"], b["children"])
	assert.Equal(t, `{"a":"x","z":1}`, a["value"].(map[string]any)["attributes"])
	assert.Equal(t, a["value"].(map[string]any)["attributes"], b["value"].(map[string]any)["attributes"])
}

func TestDeTraceTree_ChildrenIsJSONString(t *testing.T) {
	const body = `{"functions": [{
	  "value": {"span_id": "a", "span_name": "root"},
	  "children": [{"value": {"span_id": "b", "span_name": "child"},
	                "children": [{"value": {"span_id": "c", "span_name": "grandchild"}, "children": []}]}]
	}]}`
	ts := readDatasourceForTest(t, (&DeTraceTree{}).NewDatasourceManager, body)

	functionType := ts.Type("functions").(types.ListType).ElemType.(types.ObjectType)
	assert.Equal(t, types.StringType, functionType.AttrTypes["children"], "children must be a JSON string, not a nested schema")

	functions := is.ConvertAttrValueToRaw(ts.RawValues()["functions"], ts.Type("functions")).([]any)
	require.Len(t, functions, 1)

	var children []map[string]any
	require.NoError(t, json.Unmarshal([]byte(functions[0].(map[string]any)["children"].(string)), &children))
	require.Len(t, children, 1)
	assert.Equal(t, "child", children[0]["value"].(map[string]any)["span_name"])
	grandchild := children[0]["children"].([]any)[0].(map[string]any)
	assert.Equal(t, "grandchild", grandchild["value"].(map[string]any)["span_name"])
}
