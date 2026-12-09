// Copyright (c) HashiCorp, Inc.

package provider

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	version "github.com/hashicorp/go-version"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	is "github.com/vast-data/terraform-provider-vastdata/vastdata/internalstate"
)

// dsReadCase configures dsReadManager: what each hook returns.
type dsReadCase struct {
	name        string
	configName  any // nil leaves "name" unset in the config
	allowEmpty  bool
	subResource bool

	prepareErr error
	readRecord DisplayableRecord
	readErr    error
	transform  func(Record) Record
	subRecord  Record
	subErr     error
	afterErr   error
}

// dsReadManager implements every data source read hook, plus TransformResponseRecord and
// GetSubResources, and records the call order.
type dsReadManager struct {
	state is.ResourceState
	log   *[]string
	c     dsReadCase
}

func (m *dsReadManager) NewDatasourceManager(map[string]attr.Value, any) DataSourceManager {
	return m
}
func (m *dsReadManager) TfState() is.ResourceState                 { return m.state }
func (m *dsReadManager) API(_ *VMSRest) VastResourceAPIWithContext { return nil }

func (m *dsReadManager) PrepareReadDatasource(context.Context, *VMSRest) error {
	*m.log = append(*m.log, "PrepareRead")
	return m.c.prepareErr
}
func (m *dsReadManager) ReadDatasource(context.Context, *VMSRest) (DisplayableRecord, error) {
	*m.log = append(*m.log, "Read")
	return m.c.readRecord, m.c.readErr
}
func (m *dsReadManager) TransformResponseRecord(r Record) Record {
	*m.log = append(*m.log, "Transform")
	if m.c.transform != nil {
		return m.c.transform(r)
	}
	return r
}
func (m *dsReadManager) GetSubResources(context.Context, *VMSRest, Record, *version.Version) (Record, error) {
	*m.log = append(*m.log, "SubResources")
	return m.c.subRecord, m.c.subErr
}
func (m *dsReadManager) AfterReadDatasource(context.Context, *VMSRest) error {
	*m.log = append(*m.log, "AfterRead")
	return m.c.afterErr
}

var dsReadSchema = dschema.Schema{Attributes: map[string]dschema.Attribute{
	"id":    dschema.Int64Attribute{Optional: true, Computed: true},
	"name":  dschema.StringAttribute{Optional: true, Computed: true},
	"state": dschema.StringAttribute{Computed: true},
	"extra": dschema.StringAttribute{Computed: true},
}}

// newReadDatasource builds a configured Datasource whose manager is a dsReadManager.
func newReadDatasource(c dsReadCase, log *[]string) *Datasource {
	d := &Datasource{
		newManager: func(raw map[string]attr.Value, s any) DataSourceManager {
			hints := &is.TFStateHints{
				AllowEmptySearchParams: c.allowEmpty,
				TFStateHintsForCustom: &is.TFStateHintsForCustom{
					Description: "test", MarkdownDescription: "test",
					SchemaAttributes: map[string]any{
						"id": dsReadSchema.Attributes["id"], "name": dsReadSchema.Attributes["name"],
						"state": dsReadSchema.Attributes["state"], "extra": dsReadSchema.Attributes["extra"],
					},
				},
			}
			if c.subResource {
				hints.SubResources = []is.SubResourceHint{{SchemaKey: "extra"}}
			}
			if s == nil {
				s = dsReadSchema
			}
			return &dsReadManager{state: is.NewResourceState(raw, s, hints), log: log, c: c}
		},
		managerName: "ds",
	}
	var resp datasource.ConfigureResponse
	d.configureImpl(context.Background(), datasource.ConfigureRequest{ProviderData: &ProviderData{}}, &resp)
	return d
}

func newReadRequest(t *testing.T, c dsReadCase) (datasource.ReadRequest, *datasource.ReadResponse) {
	t.Helper()
	ctx := context.Background()
	objType := dsReadSchema.Type().TerraformType(ctx)
	name := tftypes.NewValue(tftypes.String, nil)
	if c.configName != nil {
		name = tftypes.NewValue(tftypes.String, c.configName)
	}
	config := tftypes.NewValue(objType, map[string]tftypes.Value{
		"id":    tftypes.NewValue(tftypes.Number, nil),
		"name":  name,
		"state": tftypes.NewValue(tftypes.String, nil),
		"extra": tftypes.NewValue(tftypes.String, nil),
	})
	req := datasource.ReadRequest{Config: tfsdk.Config{Schema: dsReadSchema, Raw: config}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: dsReadSchema, Raw: tftypes.NewValue(objType, nil)}}
	return req, resp
}

func dsReadCases() []dsReadCase {
	ok := Record{"id": int64(7), "name": "pool-a", "state": "ACTIVE"}
	return []dsReadCase{
		{name: "success", configName: "pool-a", readRecord: ok},
		{name: "untyped nil record", configName: "pool-a", readRecord: nil},
		{
			name: "typed nil record still transformed", configName: "pool-a", readRecord: Record(nil),
			transform: func(r Record) Record {
				if r == nil {
					return Record{"state": "FROM-TRANSFORM"}
				}
				return r
			},
		},
		{name: "prepare fails", configName: "pool-a", prepareErr: errors.New("prepare-boom")},
		{name: "read fails", configName: "pool-a", readErr: errors.New("read-boom")},
		{name: "read not found", configName: "pool-a", readErr: notFoundErr("vippools", "name=pool-a")},
		{name: "unexpected record type", configName: "pool-a", readRecord: RecordSet{ok}},
		{name: "sub-resources merged", configName: "pool-a", readRecord: Record{"id": int64(7)}, subResource: true, subRecord: Record{"extra": "sub"}},
		{name: "sub-resources fail", configName: "pool-a", readRecord: Record{"id": int64(7)}, subResource: true, subErr: errors.New("sub-boom")},
		{name: "fill state fails", configName: "pool-a", readRecord: Record(nil)},
		{name: "after read fails", configName: "pool-a", readRecord: ok, afterErr: errors.New("after-boom")},
		{name: "empty search params", readRecord: ok},
		{name: "empty search params allowed", allowEmpty: true, readRecord: ok},
	}
}

// Terraform's data source read must behave exactly as it did before it was moved onto
// DataSourceLifecycle: same hooks in the same order, same state, same diagnostics.
func TestDatasourceReadImpl_KeepsTerraformBehaviour(t *testing.T) {
	type want struct {
		log     []string
		summary string
		detail  string
		state   map[string]string
	}
	wants := map[string]want{
		"success": {
			log:   []string{"PrepareRead", "Read", "Transform", "AfterRead"},
			state: map[string]string{"id": `"7"`, "name": `"pool-a"`, "state": `"ACTIVE"`},
		},
		"untyped nil record": {
			log:   []string{"PrepareRead", "Read", "AfterRead"},
			state: map[string]string{"name": `"pool-a"`},
		},
		"typed nil record still transformed": {
			log:   []string{"PrepareRead", "Read", "Transform", "AfterRead"},
			state: map[string]string{"name": `"pool-a"`, "state": `"FROM-TRANSFORM"`},
		},
		"prepare fails": {
			log: []string{"PrepareRead"}, summary: `PrepareReadDatasource["ds"]`, detail: "prepare-boom",
		},
		"read fails": {
			log: []string{"PrepareRead", "Read"}, summary: "Read[ds]: error reading datasource.", detail: "read-boom",
		},
		"read not found": {
			log: []string{"PrepareRead", "Read"}, summary: "Read[ds]: error reading datasource.",
			detail: notFoundErr("vippools", "name=pool-a").Error(),
		},
		"unexpected record type": {
			log: []string{"PrepareRead", "Read"}, summary: "Read[ds]: error reading datasource.",
			detail: "unexpected record type core.RecordSet",
		},
		"sub-resources merged": {
			log:   []string{"PrepareRead", "Read", "Transform", "SubResources", "AfterRead"},
			state: map[string]string{"id": `"7"`, "name": `"pool-a"`, "extra": `"sub"`},
		},
		"sub-resources fail": {
			log: []string{"PrepareRead", "Read", "Transform", "SubResources"}, summary: `GetSubResources["ds"]`, detail: "sub-boom",
		},
		"fill state fails": {
			log: []string{"PrepareRead", "Read", "Transform"}, summary: "Read[ds]: error filling datasource.", detail: "record is nil",
		},
		"after read fails": {
			log: []string{"PrepareRead", "Read", "Transform", "AfterRead"}, summary: `AfterReadDatasource["ds"]`, detail: "after-boom",
		},
		"empty search params": {
			log: []string{"PrepareRead"}, summary: `empty "ds" datasource.`,
			// Computed-only fields cannot be set in configuration, so they are not offered (TERF-335).
			detail: "At least one field must be set: [id name]",
		},
		"empty search params allowed": {
			log:   []string{"PrepareRead", "Read", "Transform", "AfterRead"},
			state: map[string]string{"id": `"7"`, "name": `"pool-a"`, "state": `"ACTIVE"`},
		},
	}

	for _, c := range dsReadCases() {
		t.Run(c.name, func(t *testing.T) {
			w, ok := wants[c.name]
			if !ok {
				t.Fatalf("no expectation for case %q", c.name)
			}
			var log []string
			d := newReadDatasource(c, &log)
			req, resp := newReadRequest(t, c)
			d.readImpl(context.Background(), req, resp)

			if !reflect.DeepEqual(log, w.log) {
				t.Errorf("hooks = %v, want %v", log, w.log)
			}
			if w.summary == "" {
				if resp.Diagnostics.HasError() {
					t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
				}
				for k, v := range w.state {
					got := stateAttr(t, resp.State, k)
					if got != v {
						t.Errorf("state %s = %s, want %s", k, got, v)
					}
				}
				return
			}
			errs := resp.Diagnostics.Errors()
			if len(errs) != 1 {
				t.Fatalf("diagnostics = %v, want one error", resp.Diagnostics)
			}
			if errs[0].Summary() != w.summary {
				t.Errorf("summary = %q, want %q", errs[0].Summary(), w.summary)
			}
			if !strings.Contains(errs[0].Detail(), w.detail) {
				t.Errorf("detail = %q, want it to contain %q", errs[0].Detail(), w.detail)
			}
			if w.detail != "" && !strings.HasPrefix(w.summary, "empty") && errs[0].Detail() != w.detail {
				t.Errorf("detail = %q, want exactly %q (the stage's own error)", errs[0].Detail(), w.detail)
			}
			if !resp.State.Raw.IsNull() {
				t.Errorf("state must not be written when the read fails")
			}
		})
	}
}

// stateAttr returns the attribute k of st as its tftypes string form ("7", `"x"`).
func stateAttr(t *testing.T, st tfsdk.State, k string) string {
	t.Helper()
	var obj map[string]tftypes.Value
	if err := st.Raw.As(&obj); err != nil {
		t.Fatalf("state is not an object: %v", err)
	}
	v, ok := obj[k]
	if !ok {
		t.Fatalf("state has no attribute %q", k)
	}
	s := v.String()
	if i := strings.Index(s, "<"); i >= 0 && strings.HasSuffix(s, ">") {
		s = s[i+1 : len(s)-1]
	}
	return s
}
