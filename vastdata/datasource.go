// Copyright (c) HashiCorp, Inc.

package provider

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	is "github.com/vast-data/terraform-provider-vastdata/vastdata/internalstate"
	"github.com/vast-data/terraform-provider-vastdata/vastdata/schema_generation"
)

type Datasource struct {
	newManager   DatasourceFactoryFn
	providerData *ProviderData
	managerName  string
	// lifecycle drives the read of this data source kind. It is built in Configure, like
	// Resource.lifecycle, and lives for one RPC.
	lifecycle *DataSourceLifecycle
}

func (d *Datasource) EmptyManager() DataSourceManager {
	return d.newManager(nil, nil)
}

func (d *Datasource) ManagerWithSchemaOnly(ctx context.Context) (DataSourceManager, error) {
	return newDatasourceManagerWithSchemaOnly(ctx, d.newManager)
}

// newDatasourceManagerWithSchemaOnly builds a manager whose state carries the generated
// data source schema and a zeroed (all-null) attribute map matching it. It does not depend
// on any Terraform request/response types, so Terraform and any other runtime share it.
func newDatasourceManagerWithSchemaOnly(ctx context.Context, newManager DatasourceFactoryFn) (DataSourceManager, error) {
	// Get schema for the datasource to create a proper manager
	emptyManager := newManager(nil, nil)
	hints := emptyManager.TfState().StateHints()
	schema, err := schema_generation.GetDatasourceSchema(ctx, hints)
	if err != nil {
		return nil, err
	}
	// Create a new manager with the schema and empty Raw filled according to schema types
	// Build a zeroed attr map matching the schema so TFState has all keys with Null values
	zeroRaw := make(map[string]attr.Value)
	switch sch := any(*schema).(type) {
	case dschema.Schema:
		for k, a := range sch.Attributes {
			zeroRaw[k], _, _ = is.BuildAttrValueFromAny(a.GetType(), nil)
		}
	default:
		// Fallback to passing nil Raw if schema kind unexpected
	}
	return newManager(zeroRaw, *schema), nil
}

func (d *Datasource) NewManager(config tfsdk.Config) DataSourceManager {
	out, err := is.FillFrameworkValues(config.Raw, config.Schema)
	if err != nil {
		panic(fmt.Sprintf("error filling datasource: %s", err))
	}
	return d.newManager(out, config.Schema)
}

// ----------------------------------------
//      RESOURCE INTERFACE IMPLEMENTATION
// ----------------------------------------

func (d *Datasource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	withContext(ctx, OpMetadata, d.managerName, func(ctx context.Context) {
		d.metadataImpl(ctx, req, resp)
	})
}

func (d *Datasource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	withContext(ctx, OpSchema, d.managerName, func(ctx context.Context) {
		d.schemaImpl(ctx, req, resp)
	})
}

func (d *Datasource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	withContext(ctx, OpConfigure, d.managerName, func(ctx context.Context) {
		d.configureImpl(ctx, req, resp)
	})
}

func (d *Datasource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	withContext(ctx, OpRead, d.managerName, func(ctx context.Context) {
		d.readImpl(ctx, req, resp)
	})
}

// ----------------------------------------

func (d *Datasource) metadataImpl(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = fmt.Sprintf("%s_%s", req.ProviderTypeName, d.managerName)
}

func (d *Datasource) schemaImpl(ctx context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	manager, err := d.ManagerWithSchemaOnly(ctx)
	if err != nil {
		resp.Diagnostics.AddError(
			fmt.Sprintf("error getting schema for %q datasource.", d.managerName),
			err.Error(),
		)
		return
	}

	resp.Schema = manager.TfState().SchemaDefinition().(dschema.Schema)
}

func (d *Datasource) configureImpl(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	// Check if the provider data is provided
	if req.ProviderData == nil {
		return
	}

	// Extract the provider data
	providerData, ok := req.ProviderData.(*ProviderData)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Datasource Configure Type",
			fmt.Sprintf("Expected *ProviderData, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return
	}

	d.providerData = providerData
	d.lifecycle = NewDataSourceLifecycle(providerData.Client, d.managerName)
}

func (d *Datasource) readImpl(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	manager := d.NewManager(req.Config)

	if err := d.lifecycle.Read(ctx, manager); err != nil {
		var empty *EmptySearchParamsError
		if errors.As(err, &empty) {
			visualization := is.BuildDataSourceAttributesString(manager.TfState().SchemaDefinition().(dschema.Schema).Attributes, false, 2)
			resp.Diagnostics.AddAttributeError(
				path.Root(""),
				fmt.Sprintf("empty %q datasource.", d.managerName),
				fmt.Sprintf("Schema:\n%s\nAt least one field must be set: %+v", visualization, empty.Available),
			)
			return
		}
		var stage *DataSourceStageError
		if errors.As(err, &stage) {
			resp.Diagnostics.AddError(d.stageSummary(stage.Stage), stage.Err.Error())
			return
		}
		resp.Diagnostics.AddError(fmt.Sprintf("Read[%s]", d.managerName), err.Error())
		return
	}

	if err := is.NewTFSdkSink(&resp.State).WriteState(ctx, manager.TfState()); err != nil {
		resp.Diagnostics.AddError(
			fmt.Sprintf("Read[%s]: error setting state.", d.managerName),
			err.Error(),
		)
		return
	}
}

// stageSummary is the diagnostic summary Terraform reports for a failed read stage.
func (d *Datasource) stageSummary(stage string) string {
	switch stage {
	case DataSourceStagePrepareRead:
		return fmt.Sprintf("PrepareReadDatasource[%q]", d.managerName)
	case DataSourceStageRead:
		return fmt.Sprintf("Read[%s]: error reading datasource.", d.managerName)
	case DataSourceStageSubResources:
		return fmt.Sprintf("GetSubResources[%q]", d.managerName)
	case DataSourceStageFillState:
		return fmt.Sprintf("Read[%s]: error filling datasource.", d.managerName)
	case DataSourceStageAfterRead:
		return fmt.Sprintf("AfterReadDatasource[%q]", d.managerName)
	}
	return fmt.Sprintf("Read[%s]", d.managerName)
}
