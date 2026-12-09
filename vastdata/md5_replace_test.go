// Copyright (c) HashiCorp, Inc.

package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	is "github.com/vast-data/terraform-provider-vastdata/vastdata/internalstate"
)

func TestContentMD5SchemaAttribute_ReplaceModifier(t *testing.T) {
	sch := rschema.Schema{Attributes: map[string]rschema.Attribute{
		"secret_md5": ContentMD5SchemaAttribute("secret", true),
	}}
	objType := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"secret_md5": tftypes.String}}
	obj := func(v any) tftypes.Value {
		return tftypes.NewValue(objType, map[string]tftypes.Value{"secret_md5": tftypes.NewValue(tftypes.String, v)})
	}
	replaces := func(attr rschema.StringAttribute, state tftypes.Value, prior, planned types.String) bool {
		req := planmodifier.StringRequest{
			Path:       path.Root("secret_md5"),
			Config:     tfsdk.Config{Schema: sch, Raw: obj(nil)},
			Plan:       tfsdk.Plan{Schema: sch, Raw: obj("planned")},
			PlanValue:  planned,
			State:      tfsdk.State{Schema: sch, Raw: state},
			StateValue: prior,
		}
		for _, m := range attr.PlanModifiers {
			resp := &planmodifier.StringResponse{PlanValue: planned}
			m.PlanModifyString(context.Background(), req, resp)
			require.False(t, resp.Diagnostics.HasError())
			if resp.RequiresReplace {
				return true
			}
		}
		return false
	}
	replacing := ContentMD5SchemaAttribute("secret", true)
	inPlace := ContentMD5SchemaAttribute("secret", false)
	old, rotated := types.StringValue(ContentMD5Hex("old")), types.StringValue(ContentMD5Hex("new"))

	assert.True(t, replaces(replacing, obj("x"), old, rotated), "a changed fingerprint replaces")
	assert.True(t, replaces(replacing, obj("x"), old, types.StringUnknown()), "a fingerprint known after apply may differ")
	assert.True(t, replaces(replacing, obj("x"), old, types.StringNull()), "a cleared secret replaces")
	assert.False(t, replaces(replacing, obj("x"), old, old), "the same fingerprint keeps the resource")
	assert.False(t, replaces(replacing, obj(nil), types.StringNull(), rotated), "the first fingerprint after import is recorded")
	assert.False(t, replaces(replacing, tftypes.NewValue(objType, nil), types.StringNull(), rotated), "create")
	assert.False(t, replaces(inPlace, obj("x"), old, rotated), "requiresReplace=false updates in place")
}

// The framework runs attribute plan modifiers before ModifyPlan, on the fingerprint
// Terraform proposed (the prior one, kept by UseStateForUnknown). These tests drive
// Resource.ModifyPlan with that request, as the framework sends it.
type fingerprintPlan struct {
	t       *testing.T
	sch     rschema.Schema
	objType tftypes.Object
	r       *Resource
}

func newFingerprintPlan(t *testing.T, requiresReplace bool) *fingerprintPlan {
	sch := rschema.Schema{Attributes: map[string]rschema.Attribute{
		"id":         rschema.Int64Attribute{Computed: true},
		"name":       rschema.StringAttribute{Optional: true, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
		"secret":     rschema.StringAttribute{Required: true, WriteOnly: true, Sensitive: true},
		"secret_md5": ContentMD5SchemaAttribute("secret", requiresReplace),
	}}
	hints := &is.TFStateHints{
		WriteOnlyFields:    []string{"secret"},
		WriteOnlyMD5Fields: []string{"secret"},
		SensitiveFields:    []string{"secret"},
	}
	return &fingerprintPlan{
		t: t, sch: sch, r: buildTestResourceWithSchema(sch, hints),
		objType: sch.Type().TerraformType(context.Background()).(tftypes.Object),
	}
}

func (f *fingerprintPlan) obj(id, secret, md5 any) tftypes.Value {
	return tftypes.NewValue(f.objType, map[string]tftypes.Value{
		"id":         tftypes.NewValue(tftypes.Number, id),
		"name":       tftypes.NewValue(tftypes.String, "n"),
		"secret":     tftypes.NewValue(tftypes.String, secret),
		"secret_md5": tftypes.NewValue(tftypes.String, md5),
	})
}

// modifyPlan plans configSecret against a resource whose stored fingerprint is priorMD5
// (create when exists is false). It returns the replaced paths and the planned fingerprint.
func (f *fingerprintPlan) modifyPlan(exists bool, priorMD5, configSecret any) (path.Paths, types.String) {
	f.t.Helper()
	ctx := context.Background()
	prior := tftypes.NewValue(f.objType, nil)
	proposed := f.obj(tftypes.UnknownValue, nil, tftypes.UnknownValue)
	if exists {
		prior = f.obj(1, nil, priorMD5)
		proposed = prior
	}
	req := resource.ModifyPlanRequest{
		Config: tfsdk.Config{Schema: f.sch, Raw: f.obj(nil, configSecret, nil)},
		Plan:   tfsdk.Plan{Schema: f.sch, Raw: proposed},
		State:  tfsdk.State{Schema: f.sch, Raw: prior},
	}
	resp := &resource.ModifyPlanResponse{Plan: req.Plan}
	f.r.ModifyPlan(ctx, req, resp)
	require.False(f.t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var md5 types.String
	require.False(f.t, resp.Plan.GetAttribute(ctx, path.Root("secret_md5"), &md5).HasError())
	return resp.RequiresReplace, md5
}

func TestModifyPlan_ChangedFingerprintRequiresReplace(t *testing.T) {
	f := newFingerprintPlan(t, true)

	replaced, md5 := f.modifyPlan(true, ContentMD5Hex("old"), "new")
	assert.Equal(t, path.Paths{path.Root("secret_md5")}, replaced, "TERF-334")
	assert.Equal(t, ContentMD5Hex("new"), md5.ValueString())

	replaced, md5 = f.modifyPlan(true, ContentMD5Hex("old"), tftypes.UnknownValue)
	assert.Equal(t, path.Paths{path.Root("secret_md5")}, replaced)
	assert.True(t, md5.IsUnknown())
}

func TestModifyPlan_SameFingerprintKeepsResource(t *testing.T) {
	f := newFingerprintPlan(t, true)
	replaced, md5 := f.modifyPlan(true, ContentMD5Hex("old"), "old")
	assert.Empty(t, replaced)
	assert.Equal(t, ContentMD5Hex("old"), md5.ValueString())
}

func TestModifyPlan_FirstFingerprintAfterImportKeepsResource(t *testing.T) {
	f := newFingerprintPlan(t, true)
	replaced, md5 := f.modifyPlan(true, nil, "imported")
	assert.Empty(t, replaced)
	assert.Equal(t, ContentMD5Hex("imported"), md5.ValueString())
}

func TestModifyPlan_CreateHasNoReplace(t *testing.T) {
	f := newFingerprintPlan(t, true)
	replaced, md5 := f.modifyPlan(false, nil, "first")
	assert.Empty(t, replaced)
	assert.Equal(t, ContentMD5Hex("first"), md5.ValueString())
}

// Secrets that can be patched keep updating in place, and attributes ModifyPlan leaves
// alone are not checked again (name has RequiresReplace and is unchanged).
func TestModifyPlan_InPlaceFingerprintStaysUpdate(t *testing.T) {
	f := newFingerprintPlan(t, false)
	replaced, md5 := f.modifyPlan(true, ContentMD5Hex("old"), "new")
	assert.Empty(t, replaced)
	assert.Equal(t, ContentMD5Hex("new"), md5.ValueString())
}

func licenseState(t *testing.T, md5 attr.Value) is.ResourceState {
	t.Helper()
	m, err := NewResourceManagerByName(context.Background(), "license")
	require.NoError(t, err)
	st := m.TfState()
	st.SetOrAdd("id", int64(20))
	st.SetOrAdd("name", "License")
	st.RawValues()["license_key_md5"] = md5
	return st
}

func TestChangedCreateOnlySecrets(t *testing.T) {
	old, rotated := types.StringValue(ContentMD5Hex("k1")), types.StringValue(ContentMD5Hex("k2"))

	assert.Equal(t, []string{"license_key"}, changedCreateOnlySecrets(licenseState(t, old), licenseState(t, rotated)))
	assert.Equal(t, []string{"license_key"}, changedCreateOnlySecrets(licenseState(t, old), licenseState(t, types.StringNull())))
	assert.Empty(t, changedCreateOnlySecrets(licenseState(t, old), licenseState(t, old)))
	assert.Empty(t, changedCreateOnlySecrets(licenseState(t, types.StringNull()), licenseState(t, rotated)),
		"the first fingerprint after import is recorded, not a change")
	assert.Empty(t, changedCreateOnlySecrets(nil, licenseState(t, rotated)))

	m, err := NewResourceManagerByName(context.Background(), "user")
	require.NoError(t, err)
	before, after := m.TfState(), m.TfState().Copy()
	before.RawValues()["password_md5"] = old
	after.RawValues()["password_md5"] = rotated
	assert.Empty(t, changedCreateOnlySecrets(before, after), "a patchable secret is sent in the update")
}

// If a changed license_key ever reaches Update again, apply fails instead of reporting
// success with the old key still on the cluster (TERF-334).
func TestLicenseUpdate_ChangedKeyFailsWithoutCallingAPI(t *testing.T) {
	newLicense := func(md5 attr.Value) ResourceManager {
		return &License{tfstate: licenseState(t, md5)}
	}
	current := newLicense(types.StringValue(ContentMD5Hex("k1")))
	desired := newLicense(types.StringValue(ContentMD5Hex("k2")))
	desired.TfState().SetOrAdd("license_key", "k2")

	err := NewResourceLifecycle(&VMSRest{}, "license").Update(context.Background(), current, desired)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "license_key changed but cannot be updated in place")
	assert.Equal(t, ContentMD5Hex("k1"), current.TfState().String("license_key_md5"), "state keeps the applied key")
}
