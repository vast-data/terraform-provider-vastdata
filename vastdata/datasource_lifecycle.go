// Copyright (c) HashiCorp, Inc.

package provider

import (
	"context"
	"fmt"
	"sort"

	is "github.com/vast-data/terraform-provider-vastdata/vastdata/internalstate"
	"github.com/vast-data/terraform-provider-vastdata/vastdata/logging"
)

// DataSourceLifecycle ----------------
// Framework-agnostic data source read
// ------------------------------------
//
// DataSourceLifecycle drives a DataSourceManager's read hooks (PrepareReadDatasource /
// ReadDatasource / AfterReadDatasource, TransformResponseRecord, GetSubResources) and the
// default search-by-fields read used when a manager has no ReadDatasource.
//
// Like ResourceLifecycle it knows nothing about Terraform: the manager's state is seeded by
// the caller and updated in place, so the caller can persist it through an is.StateSink.
// A data source only reads: there is no Create, Update or Delete.
type DataSourceLifecycle struct {
	DataSourceCallbacks

	// Rest is the connected VAST client.
	Rest *VMSRest
	// Name is the manager's snake_case name, used in errors and logs.
	Name string
}

// NewDataSourceLifecycle returns a lifecycle bound to a client and data source name.
func NewDataSourceLifecycle(rest *VMSRest, name string) *DataSourceLifecycle {
	return &DataSourceLifecycle{Rest: rest, Name: name}
}

// EmptySearchParamsError is returned by DataSourceLifecycle.Read when the state sets none
// of the fields the data source can be looked up by.
type EmptySearchParamsError struct {
	Name string
	// Available are the fields that could have been set, sorted.
	Available []string
}

func (e *EmptySearchParamsError) Error() string {
	return fmt.Sprintf("empty %q datasource: at least one field must be set: %v", e.Name, e.Available)
}

// Stages of DataSourceLifecycle.Read, as reported by DataSourceStageError.
const (
	DataSourceStagePrepareRead  = "PrepareReadDatasource"
	DataSourceStageRead         = "read"
	DataSourceStageSubResources = "GetSubResources"
	DataSourceStageFillState    = "fill state"
	DataSourceStageAfterRead    = "AfterReadDatasource"
)

// DataSourceStageError is the error of one stage of DataSourceLifecycle.Read. It lets a
// caller report each stage its own way; Err is the cause as the stage returned it.
type DataSourceStageError struct {
	Stage string
	Name  string
	Err   error
}

func (e *DataSourceStageError) Error() string {
	return fmt.Sprintf("%s[%s]: %v", e.Stage, e.Name, e.Err)
}

func (e *DataSourceStageError) Unwrap() error { return e.Err }

func (l *DataSourceLifecycle) stageErr(stage string, err error) error {
	return &DataSourceStageError{Stage: stage, Name: l.Name, Err: err}
}

// Read looks up the object manager's state describes and fills the state from it.
// Finding nothing is an error, as in Terraform: a data source must find what it describes.
// Errors wrap their cause, so vast_client.IsNotFoundErr tells a missing object apart.
func (l *DataSourceLifecycle) Read(ctx context.Context, manager DataSourceManager) error {
	state := manager.TfState()

	if err := l.runPrepareReadDatasource(ctx, manager); err != nil {
		return l.stageErr(DataSourceStagePrepareRead, err)
	}
	logging.Debug(ctx, fmt.Sprintf("Read[%q] - state:\n%s\n", l.Name, state.Pretty()))

	if err := l.checkSearchable(ctx, state); err != nil {
		return err
	}

	record, customRead, err := l.runReadDatasource(ctx, manager)
	if !customRead {
		logging.Debug(ctx, fmt.Sprintf("Read[%s]: use default implementation.", l.Name))
		record, err = getRecordBySearchParams(ctx, manager.API(l.Rest), state, nil, l.Name, "Read")
	}
	if err != nil {
		return l.stageErr(DataSourceStageRead, err)
	}

	// A typed nil Record is still a record: the response transform may build one from it.
	if record != nil {
		rec, ok := record.(Record)
		if !ok {
			return l.stageErr(DataSourceStageRead, fmt.Errorf("unexpected record type %T", record))
		}
		rec = runTransformResponseRecord(manager, rec)

		// Automatically populate _id fields from nested objects
		// e.g., extract local_provider_id from local_provider.id
		PopulateIDFieldsFromNestedObjects(ctx, state, rec)

		if err = mergeSubResources(ctx, manager, l.Rest, rec, l.Name); err != nil {
			return l.stageErr(DataSourceStageSubResources, err)
		}
		if err = state.FillFromRecord(rec); err != nil {
			return l.stageErr(DataSourceStageFillState, err)
		}
	} else {
		logging.Debug(ctx, fmt.Sprintf("Read[%s]: no record returned, skipping state update.", l.Name))
	}

	if err = l.runAfterReadDatasource(ctx, manager); err != nil {
		return l.stageErr(DataSourceStageAfterRead, err)
	}
	return nil
}

// checkSearchable fails with *EmptySearchParamsError when the state sets no field the
// data source can be looked up by, unless StateHints.AllowEmptySearchParams allows it.
func (l *DataSourceLifecycle) checkSearchable(ctx context.Context, state is.ResourceState) error {
	if h := state.StateHints(); h != nil && h.AllowEmptySearchParams {
		return nil
	}
	if len(getSearchParams(ctx, state, nil)) > 0 {
		return nil
	}
	available := state.GetFilteredValues(
		is.FilterOr,
		nil,
		is.SearchEmpty,
		is.SearchOptional,
		is.SearchRequired,
		is.SearchPrimitivesOnly,
	)
	keys := make([]string, 0, len(available))
	for k := range available {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return &EmptySearchParamsError{Name: l.Name, Available: keys}
}

// runReadDatasource runs the manager's ReadDatasource and reports whether it has one.
func (l *DataSourceLifecycle) runReadDatasource(ctx context.Context, m DataSourceManager) (DisplayableRecord, bool, error) {
	imp, ok := m.(ReadDatasource)
	if !ok {
		return nil, false, nil
	}
	logging.Debug(ctx, fmt.Sprintf("ReadDatasource[%s]: do.", l.Name))
	record, err := imp.ReadDatasource(ctx, l.Rest)
	return record, true, err
}

// The manager's own hook runs first, then the lifecycle's callbacks. A failing hook is
// returned immediately, and no callback of that stage runs.

func (l *DataSourceLifecycle) runPrepareReadDatasource(ctx context.Context, m DataSourceManager) error {
	if imp, ok := m.(PrepareReadDatasource); ok {
		logging.Debug(ctx, fmt.Sprintf("PrepareReadDatasource[%s]: do.", l.Name))
		if err := imp.PrepareReadDatasource(ctx, l.Rest); err != nil {
			return err
		}
	}
	return l.ExecutePrepareReadDatasourceCallbacks(ctx, l.Rest)
}

func (l *DataSourceLifecycle) runAfterReadDatasource(ctx context.Context, m DataSourceManager) error {
	if imp, ok := m.(AfterReadDatasource); ok {
		logging.Debug(ctx, fmt.Sprintf("AfterReadDatasource[%s]: do.", l.Name))
		if err := imp.AfterReadDatasource(ctx, l.Rest); err != nil {
			return err
		}
	}
	return l.ExecuteAfterReadDatasourceCallbacks(ctx, l.Rest)
}

// -----------------
// Data source callbacks
// -----------------

// DataSourceCallbacks stores the callbacks of the read stages. DataSourceLifecycle embeds
// it, which makes the lifecycle a DataSourceCallbackExecutor. The zero value has no callbacks.
type DataSourceCallbacks struct {
	prepareRead []func(context.Context, *VMSRest) error
	afterRead   []func(context.Context, *VMSRest) error
}

var _ DataSourceCallbackExecutor = (*DataSourceCallbacks)(nil)

func (c *DataSourceCallbacks) AddPrepareReadDatasourceCallback(fn func(context.Context, *VMSRest) error) {
	c.prepareRead = append(c.prepareRead, fn)
}

func (c *DataSourceCallbacks) ExecutePrepareReadDatasourceCallbacks(ctx context.Context, rest *VMSRest) error {
	return runAll(c.prepareRead, func(fn func(context.Context, *VMSRest) error) error {
		return fn(ctx, rest)
	})
}

func (c *DataSourceCallbacks) AddAfterReadDatasourceCallback(fn func(context.Context, *VMSRest) error) {
	c.afterRead = append(c.afterRead, fn)
}

func (c *DataSourceCallbacks) ExecuteAfterReadDatasourceCallbacks(ctx context.Context, rest *VMSRest) error {
	return runAll(c.afterRead, func(fn func(context.Context, *VMSRest) error) error {
		return fn(ctx, rest)
	})
}
