// Copyright (c) HashiCorp, Inc.

package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	vast_client "github.com/vast-data/go-vast-client"
)

// fakeComputeClusterVMS answers the calls a compute cluster create makes, shaped like the
// responses in TERF-338: POST returns the cluster with an embedded async_task.
type fakeComputeClusterVMS struct {
	mu       sync.Mutex
	created  bool
	requests []string
	// postResponse overrides the POST /computeclusters/ body.
	postResponse map[string]any
}

var apiPath = regexp.MustCompile(`^/api/[^/]+(/.*)$`)

func (f *fakeComputeClusterVMS) cluster(state string) map[string]any {
	return map[string]any{
		"id":               4,
		"guid":             "f4dbcc85-9021-4d0a-bd58-80528ade5d8e",
		"name":             "tfcc-create",
		"netmask":          "255.255.0.0",
		"static_ip_ranges": []any{[]any{"172.27.162.60", "172.27.162.63"}},
		"state":            state,
	}
}

func (f *fakeComputeClusterVMS) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m := apiPath.FindStringSubmatch(r.URL.Path)
	if m == nil {
		http.NotFound(w, r)
		return
	}
	p := m[1]
	f.requests = append(f.requests, r.Method+" "+p)
	reply := func(code int, body any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(body)
	}
	switch {
	case r.Method == http.MethodGet && p == "/computeclusters/":
		results := []any{}
		if f.created {
			results = append(results, f.cluster("ACTIVE"))
		}
		reply(http.StatusOK, map[string]any{"count": len(results), "next": nil, "previous": nil, "results": results})
	case r.Method == http.MethodPost && p == "/computeclusters/":
		f.created = true
		body := f.postResponse
		if body == nil {
			body = f.cluster("CREATING")
			body["async_task"] = map[string]any{
				"id": 42, "name": "create_compute_cluster",
				"guid": "0c7e4bb4-6b4e-4e57-9d1a-2f0f2b0d6a42", "state": "RUNNING",
			}
		}
		reply(http.StatusCreated, body)
	case r.Method == http.MethodGet && p == "/vtasks/42/":
		reply(http.StatusOK, map[string]any{
			"id": 42, "state": "COMPLETED", "name": "create_compute_cluster",
			"info": map[string]any{"kwargs": map[string]any{"compute_cluster_id": 4}, "compute_cluster_id": 4},
		})
	case r.Method == http.MethodGet && p == "/computeclusters/4/":
		reply(http.StatusOK, f.cluster("ACTIVE"))
	case r.Method == http.MethodDelete:
		f.created = false
		reply(http.StatusOK, map[string]any{})
	case r.Method == http.MethodGet:
		// Sub-resources (services, deployments, tenants, dashboard) of the new cluster.
		reply(http.StatusOK, []any{})
	default:
		reply(http.StatusMethodNotAllowed, map[string]any{"detail": "unexpected " + r.Method + " " + p})
	}
}

func (f *fakeComputeClusterVMS) calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.requests...)
}

func newFakeVMSRest(t *testing.T, h http.Handler) *VMSRest {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	require.NoError(t, err)
	port, err := strconv.ParseUint(u.Port(), 10, 64)
	require.NoError(t, err)
	timeout := 10 * time.Second
	rest, err := vast_client.NewVMSRest(&vast_client.VMSConfig{
		Host:     u.Hostname(),
		Port:     port,
		ApiToken: "test-token",
		Timeout:  &timeout,
	})
	require.NoError(t, err)
	return rest
}

func newComputeClusterManager(t *testing.T) ResourceManager {
	t.Helper()
	m, err := NewResourceManagerByName(context.Background(), "compute_cluster")
	require.NoError(t, err)
	m.TfState().Set("name", "tfcc-create")
	m.TfState().Set("netmask", "255.255.0.0")
	return m
}

func hasCall(calls []string, call string) bool {
	for _, c := range calls {
		if c == call {
			return true
		}
	}
	return false
}

// TERF-338: the create response is the cluster with an async_task that has no
// compute_cluster_id. Create must take the id from the cluster record, not fail and
// roll back the cluster it just created.
func TestComputeClusterCreate_EmbeddedAsyncTaskResolvesTheCreatedCluster(t *testing.T) {
	fake := &fakeComputeClusterVMS{}
	rest := newFakeVMSRest(t, fake)
	m := newComputeClusterManager(t)

	require.NoError(t, NewResourceLifecycle(rest, "compute_cluster").Create(context.Background(), m))

	calls := fake.calls()
	assert.True(t, hasCall(calls, "POST /computeclusters/"), "calls=%v", calls)
	assert.True(t, hasCall(calls, "GET /vtasks/42/"), "create waits for the task: calls=%v", calls)
	assert.True(t, hasCall(calls, "GET /computeclusters/4/"), "state is read from the created cluster: calls=%v", calls)
	for _, c := range calls {
		assert.NotRegexp(t, `^DELETE `, c, "a successful create must not roll back: calls=%v", calls)
	}
	assert.Equal(t, int64(4), m.TfState().Int64("id"))
	assert.Equal(t, "ACTIVE", m.TfState().String("state"), "state comes from the cluster after the task, not the CREATING POST response")
}

func TestComputeClusterResolveRecordAfterAsyncTask(t *testing.T) {
	fake := &fakeComputeClusterVMS{}
	rest := newFakeVMSRest(t, fake)
	ctx := context.Background()

	cases := []struct {
		name   string
		record Record
		known  int64 // id already in state (update), 0 on create
		want   int64
	}{
		{
			name:   "cluster with embedded task on create (TERF-338)",
			record: Record{"id": float64(4), "name": "tfcc-create", "async_task": map[string]any{"id": float64(42), "state": "RUNNING"}},
			want:   4,
		},
		{
			name:   "embedded task info names the cluster",
			record: Record{"id": float64(4), "async_task": map[string]any{"id": float64(42), "info": map[string]any{"compute_cluster_id": float64(4)}}},
			want:   4,
		},
		{
			name:   "embedded task info wins over the record id",
			record: Record{"async_task": map[string]any{"id": float64(42), "info": map[string]any{"compute_cluster_id": float64(4)}}},
			want:   4,
		},
		{
			name:   "bare task record names the cluster in info",
			record: Record{"id": float64(42), "@resourceType": "VTask", "info": map[string]any{"kwargs": map[string]any{"compute_cluster_id": float64(4)}}},
			want:   4,
		},
		{
			name:   "bare task record without info falls back to the id in state",
			record: Record{"id": float64(42), "@resourceType": "VTask"},
			known:  4,
			want:   4,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := newComputeClusterManager(t).(*ComputeCluster)
			if tc.known != 0 {
				m.TfState().Set("id", tc.known)
			}
			got, err := m.ResolveRecordAfterAsyncTask(ctx, rest, tc.record)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got.RecordID())
			assert.Equal(t, "ACTIVE", got["state"], "the record is re-read from GET /computeclusters/{id}/")
		})
	}

	t.Run("bare task record with no cluster id anywhere is an error", func(t *testing.T) {
		m := newComputeClusterManager(t).(*ComputeCluster)
		_, err := m.ResolveRecordAfterAsyncTask(ctx, rest, Record{"id": float64(42), "@resourceType": "VTask"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "cluster id is unknown")
	})

	t.Run("a record without a task is returned unchanged", func(t *testing.T) {
		m := newComputeClusterManager(t).(*ComputeCluster)
		rec := Record{"id": float64(4), "name": "tfcc-create", "state": "ACTIVE"}
		got, err := m.ResolveRecordAfterAsyncTask(ctx, rest, rec)
		require.NoError(t, err)
		assert.Equal(t, rec, got)
	})
}
