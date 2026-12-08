// Copyright (c) HashiCorp, Inc.
package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	is "github.com/vast-data/terraform-provider-vastdata/vastdata/internalstate"
	"github.com/vast-data/terraform-provider-vastdata/vastdata/schema_generation"
)

// TERF-333: an omitted tenant_id must reach VMS as an explicit null (All Tenants);
// an absent key makes VMS bind the pool to the default tenant.
func TestVipPool_CreateSendsNullTenantID(t *testing.T) {
	var gotBody map[string]any
	rest := newMockClusterEkmRest(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`[]`))
			return
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&gotBody))
		_, _ = w.Write([]byte(`{"id": 7, "name": "p1", "tenant_id": null}`))
	})

	proto := (&VipPool{}).NewResourceManager(nil, nil)
	schema, err := schema_generation.GetResourceSchema(context.Background(), proto.TfState().StateHints())
	require.NoError(t, err)
	raw := make(map[string]attr.Value, len(schema.Attributes))
	for k, a := range schema.Attributes {
		raw[k], _, _ = is.BuildAttrValueFromAny(a.GetType(), nil)
	}
	raw["name"] = types.StringValue("p1")
	raw["role"] = types.StringValue("PROTOCOLS")
	mgr := (&VipPool{}).NewResourceManager(raw, *schema).(*VipPool)

	_, err = mgr.CreateResource(context.Background(), rest)
	require.NoError(t, err)

	require.Contains(t, gotBody, "tenant_id")
	assert.Nil(t, gotBody["tenant_id"])
}
