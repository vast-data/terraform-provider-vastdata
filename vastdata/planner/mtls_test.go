// Copyright (c) HashiCorp, Inc.

package planner

import (
	"context"
	"encoding/base64"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	vsd "github.com/vast-data/terraform-provider-vastdata/vastdata"
	is "github.com/vast-data/terraform-provider-vastdata/vastdata/internalstate"
)

const mtlsName = "de_mtls_authentication_credential"

var mtlsPEMs = []string{"certificate_authority_b64", "client_certificate_b64", "client_key_b64"}

// kubeconfig returns a kubeconfig whose CA, client certificate and key differ per variant.
func kubeconfig(variant int) any {
	b64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	return fmt.Sprintf(`apiVersion: v1
kind: Config
current-context: de-test
clusters:
- name: de-test
  cluster:
    server: https://127.0.0.1:6443
    certificate-authority-data: %s
contexts:
- name: de-test
  context: {cluster: de-test, user: de-test}
users:
- name: de-test
  user:
    client-certificate-data: %s
    client-key-data: %s
`, b64(fmt.Sprintf("ca-%d", variant)), b64(fmt.Sprintf("cert-%d", variant)), b64(fmt.Sprintf("key-%d", variant)))
}

func kubeconfigPEMs(t *testing.T, variant int) map[string]string {
	t.Helper()
	b64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	return map[string]string{
		"certificate_authority_b64": b64(fmt.Sprintf("ca-%d", variant)),
		"client_certificate_b64":    b64(fmt.Sprintf("cert-%d", variant)),
		"client_key_b64":            b64(fmt.Sprintf("key-%d", variant)),
	}
}

func mtlsConfig(f *fixture, variant int, description string) map[string]tftypes.Value {
	config := f.minimalConfig()
	config["kubeconfig_data"] = tftypes.NewValue(tftypes.String, kubeconfig(variant))
	config["description"] = tftypes.NewValue(tftypes.String, description)
	return config
}

// appliedResult runs what Update does before its PATCH (kubeconfig_data from config,
// PrepareUpdateResource) on the planned state. Terraform fails the apply with "Provider
// produced inconsistent result" when that differs from the plan.
func appliedResult(t *testing.T, f *fixture, res *Result, config map[string]tftypes.Value) map[string]string {
	t.Helper()
	desired := res.Copy()
	is.OverlayWriteOnly(desired, f.state(f.object(config)))
	m := vsd.ResourceManagerPrototypes()[mtlsName].NewResourceManager(desired.RawValues(), f.sch)
	pu, ok := m.(vsd.PrepareUpdateResource)
	require.True(t, ok)
	require.NoError(t, pu.PrepareUpdateResource(context.Background(), pu, nil))
	out := map[string]string{}
	for _, k := range mtlsPEMs {
		out[k] = m.TfState().String(k)
	}
	return out
}

func plannedPEMs(res *Result) map[string]string {
	out := map[string]string{}
	for _, k := range mtlsPEMs {
		out[k] = res.String(k)
	}
	return out
}

// TERF-336: rotating kubeconfig_data together with description sent the new certificates,
// but the plan still held the old ones, so Terraform rejected the apply.
func TestPlan_MtlsKubeconfigRotationPlansTheNewCertificates(t *testing.T) {
	f := newFixture(t, mtlsName)
	prior := f.mustApply(mtlsConfig(f, 0, "lab cluster"))
	for k, v := range kubeconfigPEMs(t, 0) {
		var got string
		require.NoError(t, attrOf(t, prior, k).As(&got))
		assert.Equal(t, v, got, "create plans the certificates from kubeconfig_data: %s", k)
	}

	rotated := mtlsConfig(f, 1, "lab cluster (rotated)")
	res := f.mustPlan(prior, rotated)
	assert.Equal(t, Update, res.Action)
	assert.ElementsMatch(t, append([]string{"description"}, mtlsPEMs...), res.Changed)
	assert.Equal(t, kubeconfigPEMs(t, 1), plannedPEMs(res))
	assert.Equal(t, plannedPEMs(res), appliedResult(t, f, res, rotated), "apply writes what the plan holds")

	params := res.GetUpdateParams(f.state(prior))
	for k, v := range kubeconfigPEMs(t, 1) {
		assert.Equal(t, v, params[k], "the PATCH sends the new %s", k)
	}
}

// Rotating only the kubeconfig used to plan nothing, so the new certificates were never sent.
func TestPlan_MtlsKubeconfigOnlyRotationIsUpdate(t *testing.T) {
	f := newFixture(t, mtlsName)
	prior := f.mustApply(mtlsConfig(f, 0, "lab cluster"))

	rotated := mtlsConfig(f, 1, "lab cluster")
	res := f.mustPlan(prior, rotated)
	assert.Equal(t, Update, res.Action)
	assert.ElementsMatch(t, mtlsPEMs, res.Changed)
	assert.Equal(t, plannedPEMs(res), appliedResult(t, f, res, rotated))
}

func TestPlan_MtlsSameKubeconfigIsNoOp(t *testing.T) {
	f := newFixture(t, mtlsName)
	config := mtlsConfig(f, 0, "lab cluster")
	prior := f.mustApply(config)

	res := f.mustPlan(prior, config)
	assert.Equal(t, NoOp, res.Action, "changed=%v", res.Changed)

	res = f.mustPlan(prior, mtlsConfig(f, 0, "lab cluster (renamed)"))
	assert.Equal(t, []string{"description"}, res.Changed, "a metadata change keeps the certificates")
	assert.Equal(t, plannedPEMs(res), appliedResult(t, f, res, mtlsConfig(f, 0, "lab cluster (renamed)")))
}

// Certificates given directly are taken as configured.
func TestPlan_MtlsDirectCertificateRotationIsUpdate(t *testing.T) {
	f := newFixture(t, mtlsName)
	direct := func(variant int) map[string]tftypes.Value {
		config := f.minimalConfig()
		for k, v := range kubeconfigPEMs(t, variant) {
			config[k] = tftypes.NewValue(tftypes.String, v)
		}
		return config
	}
	prior := f.mustApply(direct(0))
	res := f.mustPlan(prior, direct(1))
	assert.Equal(t, Update, res.Action)
	assert.Equal(t, kubeconfigPEMs(t, 1), plannedPEMs(res))
}

func TestPlan_MtlsInvalidKubeconfigFailsThePlan(t *testing.T) {
	f := newFixture(t, mtlsName)
	prior := f.mustApply(mtlsConfig(f, 0, "lab cluster"))
	bad := mtlsConfig(f, 0, "lab cluster")
	bad["kubeconfig_data"] = tftypes.NewValue(tftypes.String, "current-context: missing\n")

	_, err := f.plan(prior, bad)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "kubeconfig_data")
}
