// Copyright (c) HashiCorp, Inc.

package planner

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	vsd "github.com/vast-data/terraform-provider-vastdata/vastdata"
)

const (
	licenseKey1 = "gAAAAABrGAc_yoBT9DA-first-license-key"
	licenseKey2 = "gAAAAABrGAc_lpgV1KpdZUWQ-second-license-key"
)

func appliedLicense(key string) map[string]any {
	return map[string]any{
		"id": int64(20), "guid": "d236df96-d423-44af-b29e-eccf68044487", "name": "License",
		"state": "ACTIVE", "period": "1", "capacity": "UNLIMITED",
		"license_key_md5": vsd.ContentMD5Hex(key),
	}
}

// TERF-334: licenses have no PATCH, so a new license_key must replace the resource. It was
// planned as an in-place update that sent nothing and kept the old key on the cluster.
func TestPlan_LicenseKeyChangeIsReplace(t *testing.T) {
	res := plan(t, "license", appliedLicense(licenseKey1), map[string]any{"license_key": licenseKey2})
	assert.Equal(t, Replace, res.Action, "changed=%v", res.Changed)
	assert.Equal(t, []string{"license_key_md5"}, res.RequiresReplace)
	assert.Equal(t, []string{"license_key_md5"}, res.Changed)
	assert.Equal(t, vsd.ContentMD5Hex(licenseKey2), res.String("license_key_md5"))
	assert.True(t, res.IsNull("license_key"), "the plan holds no write-only value")
}

func TestPlan_LicenseSameKeyIsNoOp(t *testing.T) {
	res := plan(t, "license", appliedLicense(licenseKey1), map[string]any{"license_key": licenseKey1})
	assert.Equal(t, NoOp, res.Action, "changed=%v", res.Changed)
	assert.Empty(t, res.RequiresReplace)
}

// Changing back to an earlier key is a change like any other.
func TestPlan_LicenseKeyChangedBackIsReplace(t *testing.T) {
	prior := appliedLicense(licenseKey1)
	first := plan(t, "license", prior, map[string]any{"license_key": licenseKey2})
	require.Equal(t, Replace, first.Action)

	prior["license_key_md5"] = vsd.ContentMD5Hex(licenseKey2)
	back := plan(t, "license", prior, map[string]any{"license_key": licenseKey1})
	assert.Equal(t, Replace, back.Action)
	assert.Equal(t, vsd.ContentMD5Hex(licenseKey1), back.String("license_key_md5"))
}

// An imported license has no fingerprint yet (the API key is never stored). The first plan
// records it in place: the key on the server is not known to differ, so nothing is replaced
// and nothing is sent.
func TestPlan_ImportedLicenseRecordsFingerprintWithoutReplace(t *testing.T) {
	prior := appliedLicense(licenseKey1)
	delete(prior, "license_key_md5")

	res := plan(t, "license", prior, map[string]any{"license_key": licenseKey1})
	assert.Equal(t, Update, res.Action)
	assert.Empty(t, res.RequiresReplace)
	assert.Equal(t, []string{"license_key_md5"}, res.Changed)
	assert.Empty(t, res.GetUpdateParams(newState(t, "license", prior)), "no PATCH is sent for a license")
}

func TestPlan_NewLicenseIsCreate(t *testing.T) {
	res := plan(t, "license", nil, map[string]any{"license_key": licenseKey1})
	assert.Equal(t, Create, res.Action)
	assert.Empty(t, res.RequiresReplace)
	assert.Equal(t, vsd.ContentMD5Hex(licenseKey1), res.String("license_key_md5"))
}

// vastdata_manager_password has the same replace-on-fingerprint schema; its Update refuses
// to run, so a planned update failed at apply instead of changing the password.
func TestPlan_ManagerPasswordChangeIsReplace(t *testing.T) {
	f := newFixture(t, "manager_password")
	base := f.minimalConfig()
	base["password"] = tftypes.NewValue(tftypes.String, "old-password")
	prior := f.mustApply(base)

	changed := copyConfig(base)
	changed["password"] = tftypes.NewValue(tftypes.String, "new-password")
	res := f.mustPlan(prior, changed)
	assert.Equal(t, Replace, res.Action, "changed=%v", res.Changed)
	assert.Equal(t, []string{"password_md5"}, res.RequiresReplace)

	assert.Equal(t, NoOp, f.mustPlan(prior, base).Action)
}

// replacesOnChange reports whether a plan modifier of top-level string attribute k asks for
// a replacement when its value changes from a known one.
func (f *fixture) replacesOnChange(k string) bool {
	f.t.Helper()
	sa, ok := f.sch.Attributes[k].(rschema.StringAttribute)
	if !ok {
		return false
	}
	ctx := context.Background()
	prior := f.object(map[string]tftypes.Value{k: tftypes.NewValue(tftypes.String, "before")})
	planned := f.object(map[string]tftypes.Value{k: tftypes.NewValue(tftypes.String, "after")})
	req := planmodifier.StringRequest{
		Path:        path.Root(k),
		Config:      tfsdk.Config{Schema: f.sch, Raw: f.object(nil)},
		ConfigValue: types.StringNull(),
		Plan:        tfsdk.Plan{Schema: f.sch, Raw: planned},
		PlanValue:   types.StringValue("after"),
		State:       tfsdk.State{Schema: f.sch, Raw: prior},
		StateValue:  types.StringValue("before"),
	}
	for _, m := range sa.PlanModifiers {
		resp := &planmodifier.StringResponse{PlanValue: req.PlanValue}
		m.PlanModifyString(ctx, req, resp)
		require.False(f.t, resp.Diagnostics.HasError(), "%s: %v", k, resp.Diagnostics)
		if resp.RequiresReplace {
			return true
		}
	}
	return false
}

// A fingerprint whose schema asks for a replacement must plan one: the fingerprint is
// computed in ModifyPlan, after the framework ran the attribute's plan modifiers.
func TestSweep_ReplacingFingerprintsReplace(t *testing.T) {
	var covered []string
	for _, name := range sortedResourceNames() {
		f := newFixture(t, name)
		for _, field := range f.hints.WriteOnlyMD5Fields {
			if !f.replacesOnChange(field + "_md5") {
				continue
			}
			covered = append(covered, name+"/"+field)
			t.Run(name+"/"+field, func(t *testing.T) {
				f := newFixture(t, name)
				md5 := field + "_md5"
				base := f.minimalConfig()
				base[field] = f.value(field, 0)
				prior := f.mustApply(base)

				rotated := copyConfig(base)
				rotated[field] = f.value(field, 1)
				res := f.mustPlan(prior, rotated)
				assert.Equal(t, Replace, res.Action, "changed=%v", res.Changed)
				assert.Contains(t, res.RequiresReplace, md5)
			})
		}
	}
	assert.ElementsMatch(t, []string{"license/license_key", "manager_password/password"}, covered,
		"the resources whose secrets can only be set on create")
}
