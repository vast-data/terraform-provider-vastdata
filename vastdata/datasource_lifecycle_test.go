// Copyright (c) HashiCorp, Inc.

package provider

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	vast_client "github.com/vast-data/go-vast-client"
	is "github.com/vast-data/terraform-provider-vastdata/vastdata/internalstate"
)

func TestDataSourceManagerPrototypes_MatchesTerraform(t *testing.T) {
	protos := DataSourceManagerPrototypes()
	if reflect.ValueOf(protos).Pointer() != reflect.ValueOf(DataSourceManagerPrototypes()).Pointer() {
		t.Fatal("DataSourceManagerPrototypes rebuilt the map")
	}
	// vip_pool is both a resource and a data source; de_traces is a data source only.
	for _, name := range []string{"vip_pool", "user", "s3_life_cycle_rule", "de_traces"} {
		if _, ok := protos[name]; !ok {
			t.Errorf("expected datasource %q in registry", name)
		}
	}
	if got, want := len(protos), len(GetDatasourceFactories()); got != want {
		t.Errorf("registry has %d datasources, Terraform registers %d", got, want)
	}
	names := DataSourceNames()
	if len(names) != len(protos) {
		t.Fatalf("DataSourceNames has %d names, registry %d", len(names), len(protos))
	}
	for i := 1; i < len(names); i++ {
		if names[i-1] >= names[i] {
			t.Fatalf("DataSourceNames not sorted at %q, %q", names[i-1], names[i])
		}
	}
}

func TestNewDataSourceManagerByName(t *testing.T) {
	ctx := context.Background()

	m, err := NewDataSourceManagerByName(ctx, "vip_pool")
	if err != nil {
		t.Fatalf("NewDataSourceManagerByName(vip_pool): %v", err)
	}
	st := m.TfState()
	if !st.IsEnabled() || !st.HasAttribute("name") {
		t.Fatalf("expected a schema-backed state with a 'name' attribute")
	}
	if _, ok := st.SchemaDefinition().(dschema.Schema); !ok {
		t.Fatalf("expected a datasource schema, got %T", st.SchemaDefinition())
	}

	copied, err := NewDataSourceManagerFromState("vip_pool", st)
	if err != nil {
		t.Fatalf("NewDataSourceManagerFromState: %v", err)
	}
	if copied.TfState() == st {
		t.Fatalf("NewDataSourceManagerFromState must not share the state")
	}

	for _, name := range DataSourceNames() {
		m, err := NewDataSourceManagerByName(ctx, name)
		if err != nil {
			t.Errorf("NewDataSourceManagerByName(%s): %v", name, err)
			continue
		}
		if _, ok := m.TfState().SchemaDefinition().(dschema.Schema); !ok {
			t.Errorf("%s: expected a datasource schema, got %T", name, m.TfState().SchemaDefinition())
		}
	}

	if _, err := NewDataSourceManagerByName(ctx, "does_not_exist"); err == nil {
		t.Fatalf("expected an error for an unknown datasource")
	}
	if _, err := NewDataSourceManagerFromState("does_not_exist", st); err == nil {
		t.Fatalf("expected an error for an unknown datasource")
	}
}

// dsHookManager is a data source manager that implements every read hook and records the
// call order.
type dsHookManager struct {
	state is.ResourceState
	log   *[]string

	readErr    error
	prepareErr error
}

func (h *dsHookManager) record(s string) { *h.log = append(*h.log, s) }

func (h *dsHookManager) NewDatasourceManager(map[string]attr.Value, any) DataSourceManager {
	return h
}
func (h *dsHookManager) TfState() is.ResourceState                 { return h.state }
func (h *dsHookManager) API(_ *VMSRest) VastResourceAPIWithContext { return nil }

func (h *dsHookManager) PrepareReadDatasource(context.Context, *VMSRest) error {
	h.record("PrepareRead")
	return h.prepareErr
}
func (h *dsHookManager) ReadDatasource(context.Context, *VMSRest) (DisplayableRecord, error) {
	h.record("Read")
	if h.readErr != nil {
		return nil, h.readErr
	}
	return Record{"id": int64(7), "name": h.state.String("name"), "state": "ACTIVE"}, nil
}
func (h *dsHookManager) AfterReadDatasource(context.Context, *VMSRest) error {
	h.record("AfterRead")
	return nil
}

func newDSHookManager(t *testing.T, log *[]string, name string, hints *is.TFStateHints) *dsHookManager {
	t.Helper()
	schema := dschema.Schema{Attributes: map[string]dschema.Attribute{
		"id":    dschema.Int64Attribute{Optional: true, Computed: true},
		"name":  dschema.StringAttribute{Optional: true, Computed: true},
		"state": dschema.StringAttribute{Computed: true},
	}}
	nameValue := types.StringNull()
	if name != "" {
		nameValue = types.StringValue(name)
	}
	raw := map[string]attr.Value{"id": types.Int64Null(), "name": nameValue, "state": types.StringNull()}
	if hints == nil {
		hints = &is.TFStateHints{}
	}
	hints.TFStateHintsForCustom = &is.TFStateHintsForCustom{
		Description: "test", MarkdownDescription: "test",
		SchemaAttributes: map[string]any{
			"id": schema.Attributes["id"], "name": schema.Attributes["name"], "state": schema.Attributes["state"],
		},
	}
	return &dsHookManager{state: is.NewResourceState(raw, schema, hints), log: log}
}

func TestDataSourceLifecycle_Read_RunsHooksAndCallbacksInOrderAndFillsState(t *testing.T) {
	var log []string
	m := newDSHookManager(t, &log, "pool-a", nil)
	lc := NewDataSourceLifecycle(nil, "ds")
	lc.AddPrepareReadDatasourceCallback(func(context.Context, *VMSRest) error {
		m.record("cb-PrepareRead")
		return nil
	})
	lc.AddAfterReadDatasourceCallback(func(context.Context, *VMSRest) error {
		m.record("cb-AfterRead")
		return nil
	})

	if err := lc.Read(context.Background(), m); err != nil {
		t.Fatalf("Read: %v", err)
	}
	if got, want := log, []string{"PrepareRead", "cb-PrepareRead", "Read", "AfterRead", "cb-AfterRead"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("order = %v\nwant  %v", got, want)
	}
	if got := m.state.Int64("id"); got != 7 {
		t.Fatalf("state id = %d, want 7 (filled from the record)", got)
	}
	if got := m.state.String("state"); got != "ACTIVE" {
		t.Fatalf("state state = %q, want the computed value from the record", got)
	}
}

// A data source that finds nothing fails, and the caller can still tell it was not found.
func TestDataSourceLifecycle_Read_NotFoundIsAWrappedError(t *testing.T) {
	var log []string
	m := newDSHookManager(t, &log, "missing", nil)
	m.readErr = notFoundErr("vippools", "name=missing")

	err := NewDataSourceLifecycle(nil, "ds").Read(context.Background(), m)
	if err == nil {
		t.Fatal("expected an error for a missing object")
	}
	if !vast_client.IsNotFoundErr(err) {
		t.Fatalf("IsNotFoundErr(%v) = false, want true through the wrapping", err)
	}
	if !strings.Contains(err.Error(), "read[ds]") {
		t.Fatalf("error should name the stage and data source, got %q", err)
	}
	for _, entry := range log {
		if entry == "AfterRead" {
			t.Fatalf("AfterRead must not run after a failed read, log=%v", log)
		}
	}
}

func TestDataSourceLifecycle_Read_FailedPrepareSkipsReadAndCallbacks(t *testing.T) {
	var log []string
	m := newDSHookManager(t, &log, "pool-a", nil)
	m.prepareErr = errors.New("prepare-boom")
	lc := NewDataSourceLifecycle(nil, "ds")
	lc.AddPrepareReadDatasourceCallback(func(context.Context, *VMSRest) error {
		m.record("cb-PrepareRead")
		return nil
	})

	err := lc.Read(context.Background(), m)
	if !errors.Is(err, m.prepareErr) || !strings.Contains(err.Error(), "PrepareReadDatasource[ds]") {
		t.Fatalf("error = %v, want the wrapped prepare error", err)
	}
	if got, want := log, []string{"PrepareRead"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("log = %v, want %v", got, want)
	}
}

func TestDataSourceLifecycle_Read_EmptySearchParams(t *testing.T) {
	var log []string
	m := newDSHookManager(t, &log, "", nil)

	err := NewDataSourceLifecycle(nil, "ds").Read(context.Background(), m)
	var empty *EmptySearchParamsError
	if !errors.As(err, &empty) {
		t.Fatalf("error = %v, want *EmptySearchParamsError", err)
	}
	if empty.Name != "ds" || !reflect.DeepEqual(empty.Available, []string{"id", "name"}) {
		t.Fatalf("EmptySearchParamsError = %+v, want name ds and the unset settable fields", empty)
	}
	if got, want := log, []string{"PrepareRead"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("log = %v, want the read skipped", got)
	}

	// AllowEmptySearchParams lets the manager read without any field set.
	log = nil
	m = newDSHookManager(t, &log, "", &is.TFStateHints{AllowEmptySearchParams: true})
	if err := NewDataSourceLifecycle(nil, "ds").Read(context.Background(), m); err != nil {
		t.Fatalf("Read with AllowEmptySearchParams: %v", err)
	}
}

func TestDataSourceLifecycleIsACallbackExecutor(t *testing.T) {
	var _ DataSourceCallbackExecutor = NewDataSourceLifecycle(nil, "any")
}
