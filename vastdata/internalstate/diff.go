// Copyright (c) HashiCorp, Inc.

package internalstate

import (
	"encoding/json"
	"fmt"
	"math/big"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
)

// cmp.Options configured to ignore slice order for []string and [][]string comparisons
var opts = cmp.Options{
	// Sort individual string slices (e.g., []string)
	cmpopts.SortSlices(func(a, b string) bool {
		return a < b
	}),
	// Sort outer slice of []string slices (e.g., [][]string)
	cmpopts.SortSlices(func(a, b []string) bool {
		return fmt.Sprint(a) < fmt.Sprint(b)
	}),
	// Numbers are compared by value whatever their Go type: Terraform state holds int64,
	// a decoded API response float64 (or json.Number).
	cmp.FilterValues(func(a, b any) bool {
		return asNumber(a) != nil && asNumber(b) != nil
	}, cmp.Comparer(func(a, b any) bool {
		return asNumber(a).Cmp(asNumber(b)) == 0
	})),
}

// asNumber is v as an exact rational, or nil when v is not a number (NaN and ±Inf are not).
func asNumber(v any) *big.Rat {
	switch n := v.(type) {
	case int:
		return new(big.Rat).SetInt64(int64(n))
	case int8:
		return new(big.Rat).SetInt64(int64(n))
	case int16:
		return new(big.Rat).SetInt64(int64(n))
	case int32:
		return new(big.Rat).SetInt64(int64(n))
	case int64:
		return new(big.Rat).SetInt64(n)
	case uint:
		return new(big.Rat).SetUint64(uint64(n))
	case uint8:
		return new(big.Rat).SetUint64(uint64(n))
	case uint16:
		return new(big.Rat).SetUint64(uint64(n))
	case uint32:
		return new(big.Rat).SetUint64(uint64(n))
	case uint64:
		return new(big.Rat).SetUint64(n)
	case float32:
		return new(big.Rat).SetFloat64(float64(n))
	case float64:
		return new(big.Rat).SetFloat64(n)
	case json.Number:
		r, ok := new(big.Rat).SetString(string(n))
		if !ok {
			return nil
		}
		return r
	}
	return nil
}

// Equal compares expected and actual values, applying custom options to ignore slice order.
// It returns (true, "") if equal, or (false, diff string) if different.
func Equal(expected, actual any) (bool, string) {
	equal := cmp.Equal(expected, actual, opts...)
	if equal {
		return true, ""
	}
	diff := fmt.Sprintf("mismatch: %s", cmp.Diff(expected, actual, opts...))
	return false, diff
}

// DiffMap returns a new map containing only the keys from map1 that are
// missing or different in map2 (based on deep equality with slice sorting).
func DiffMap[T ~map[string]any](map1, map2 T) map[string]any {
	diff := make(map[string]any)

	for k, v1 := range map1 {
		v2, ok := map2[k]
		if !ok {
			// Key is missing in map2
			diff[k] = v1
			continue
		}

		if equal, _ := Equal(v1, v2); !equal {
			diff[k] = v1
		}
	}

	return RemoveNilValues(diff).(map[string]any)
}
