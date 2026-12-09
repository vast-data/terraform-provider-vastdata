// Copyright (c) HashiCorp, Inc.

package provider

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	vast_client "github.com/vast-data/go-vast-client"
	"github.com/vast-data/go-vast-client/openapi_schema"

	is "github.com/vast-data/terraform-provider-vastdata/vastdata/internalstate"
)

// goneAPI answers like VMS for an object deleted outside Terraform: GET by id is a 404,
// listing by guid is empty, and any other search fails the way /licenses/ rejects
// non-numeric capacity filters.
type goneAPI struct {
	*deDeleteProbeAPI
	searched []vast_client.Params
}

func (a *goneAPI) GetByIdWithContext(context.Context, any, ...vast_client.Params) (Record, error) {
	return nil, &ApiError{StatusCode: http.StatusNotFound, Body: `{"detail":"No License matches the given query."}`}
}

func (a *goneAPI) ListWithContext(context.Context, vast_client.Params) (RecordSet, error) {
	return RecordSet{}, nil
}

func (a *goneAPI) GetWithContext(_ context.Context, p vast_client.Params) (Record, error) {
	a.searched = append(a.searched, p)
	return nil, &ApiError{StatusCode: http.StatusBadRequest, Body: `{"capacity":["Enter a number."]}`}
}

type licenseOnAPI struct {
	*License
	api VastResourceAPIWithContext
}

func (m *licenseOnAPI) API(*VMSRest) VastResourceAPIWithContext { return m.api }

// appliedLicenseState is the state after the ticket's apply (TERF-335).
func appliedLicenseState(t *testing.T) is.ResourceState {
	t.Helper()
	m, err := NewResourceManagerByName(context.Background(), "license")
	require.NoError(t, err)
	st := m.TfState()
	for k, v := range map[string]any{
		"id": int64(21), "guid": "b9c61d1a-3563-4950-86fe-1e210248f38e", "name": "License",
		"state": "ACTIVE", "period": "1", "capacity": "UNLIMITED", "cpu_cores": "UNLIMITED",
		"accelerated_cpu_cores": "UNLIMITED", "start_date": "2026-12-07", "expiration_date": "2027-01-07",
		"license_key_md5": ContentMD5Hex("key"),
	} {
		st.SetOrAdd(k, v)
	}
	return st
}

// TERF-335: a license deleted outside Terraform is gone from state on refresh, so the
// next plan creates it, instead of failing on a search by its computed values.
func TestLicenseRead_DeletedOutsideTerraformIsNotFound(t *testing.T) {
	api := &goneAPI{deDeleteProbeAPI: &deDeleteProbeAPI{}}
	m := &licenseOnAPI{License: &License{tfstate: appliedLicenseState(t)}, api: api}

	exists, err := NewResourceLifecycle(&VMSRest{}, "license").Read(context.Background(), m)
	require.NoError(t, err)
	assert.False(t, exists)
	assert.Empty(t, api.searched, "a license is identified by id and guid only")
}

func TestLicenseSearchParams_IdAndGuidOnly(t *testing.T) {
	sp := appliedLicenseState(t).GetGenericSearchParams(context.Background())
	assert.Equal(t, vast_client.Params{"id": int64(21), "guid": "b9c61d1a-3563-4950-86fe-1e210248f38e"}, sp)
}

// Search parameters go into the URL of a list request. For every resource they hold only
// what identifies the object: values the user configures, filters the API documents for the
// endpoint, the id/guid/tenant keys and fields a resource declares (SearchableFields,
// SearchFilterFields, ReadOnlyFields). Never a computed-only value the API
// may not filter by, a provider-only *_md5 fingerprint, or a secret.
func TestSweep_SearchParamsHoldOnlyIdentifyingFields(t *testing.T) {
	for _, name := range ResourceNames() {
		t.Run(name, func(t *testing.T) {
			m, err := NewResourceManagerByName(context.Background(), name)
			require.NoError(t, err)
			st := m.TfState()
			sch := st.SchemaDefinition().(rschema.Schema)
			for k, a := range sch.Attributes {
				switch a.GetType().(type) {
				case basetypes.StringType:
					st.SetOrAdd(k, "v-"+k)
				case basetypes.Int64Type:
					st.SetOrAdd(k, int64(7))
				case basetypes.BoolType:
					st.SetOrAdd(k, true)
				}
			}
			hints := st.StateHints()
			if hints == nil {
				hints = &is.TFStateHints{}
			}
			var apiFilters []string
			if ref := hints.SchemaRef; ref != nil && ref.Read != nil {
				pack := openapi_schema.PackVMS
				if ref.Pack != "" {
					pack = openapi_schema.Pack(ref.Pack)
				}
				apiFilters, _ = openapi_schema.SearchableQueryParams(pack, ref.Read.Path)
			}
			for k := range st.GetGenericSearchParams(context.Background()) {
				a := sch.Attributes[k]
				identifying := slices.Contains(is.AdditionalSearchableFields, k) ||
					slices.Contains(hints.SearchFilterFields, k) ||
					slices.Contains(hints.SearchableFields, k) ||
					slices.Contains(hints.ReadOnlyFields, k) ||
					slices.Contains(apiFilters, k)
				assert.True(t, identifying || a.IsRequired() || a.IsOptional(),
					"%s is computed-only but is a search filter", k)
				assert.False(t, strings.HasSuffix(k, "_md5") && slices.Contains(hints.WriteOnlyMD5Fields, strings.TrimSuffix(k, "_md5")),
					"%s is a provider-only fingerprint", k)
				assert.NotContains(t, hints.SensitiveFields, k, "a secret is a search filter")
				assert.False(t, a.IsSensitive(), "%s is sensitive", k)
			}
		})
	}
}
