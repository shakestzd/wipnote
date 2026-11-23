package oplog

import (
	"reflect"
	"sort"
)

// Diff returns the operations that turn old into new. Either may be nil: a nil
// new is a delete. Applying the result to old always gives new.
//
// Fields are set whole, keyed map fields per key, and edges per target, so two
// copies that change different parts of a record both keep their change. An
// edge list that per-target operations cannot reproduce (a repeated target, or
// a changed order) is set whole instead.
func Diff(old, new map[string]any) []Op {
	if new == nil {
		if old == nil {
			return nil
		}
		return []Op{{Kind: KindDelete}}
	}
	var ops []Op
	for _, field := range unionKeys(old, new) {
		ov, nv := old[field], new[field]
		switch {
		case field == edgesField:
			ops = append(ops, diffEdges(asMap(ov), asMap(nv))...)
		case keyedFields[field]:
			ops = append(ops, diffKeyed(field, asMap(ov), asMap(nv))...)
		case !has(new, field):
			ops = append(ops, Op{Kind: KindUnset, Field: field})
		case !reflect.DeepEqual(ov, nv):
			ops = append(ops, Op{Kind: KindSet, Field: field, Value: encode(nv)})
		}
	}
	return ops
}

func diffKeyed(field string, old, new map[string]any) []Op {
	var ops []Op
	for _, k := range unionKeys(old, new) {
		switch {
		case !has(new, k):
			ops = append(ops, Op{Kind: KindUnset, Field: field, Key: k})
		case !has(old, k) || !reflect.DeepEqual(old[k], new[k]):
			ops = append(ops, Op{Kind: KindSet, Field: field, Key: k, Value: encode(new[k])})
		}
	}
	return ops
}

func diffEdges(old, new map[string]any) []Op {
	var ops []Op
	for _, rel := range unionKeys(old, new) {
		ol, _ := old[rel].([]any)
		nl, _ := new[rel].([]any)
		if reflect.DeepEqual(ol, nl) {
			continue
		}
		fine := diffEdgeList(rel, ol, nl)
		got, _ := asMap(Apply(map[string]any{edgesField: map[string]any{rel: ol}}, fine)[edgesField])[rel].([]any)
		if len(got) == len(nl) && (len(nl) == 0 || reflect.DeepEqual(got, nl)) {
			ops = append(ops, fine...)
			continue
		}
		ops = append(ops, Op{Kind: KindEdgesSet, Field: rel, Value: encode(nl)})
	}
	return ops
}

// diffEdgeList is the per-target diff of one relationship's edges.
func diffEdgeList(rel string, old, new []any) []Op {
	var ops []Op
	kept := map[string]bool{}
	for _, e := range new {
		kept[edgeTarget(e)] = true
	}
	for _, e := range old {
		if t := edgeTarget(e); !kept[t] {
			ops = append(ops, Op{Kind: KindEdgeDel, Field: rel, Key: t})
		}
	}
	for _, e := range new {
		t := edgeTarget(e)
		if i := edgeIndex(old, t); i >= 0 && reflect.DeepEqual(old[i], e) {
			continue
		}
		ops = append(ops, Op{Kind: KindEdgeAdd, Field: rel, Key: t, Value: encode(e)})
	}
	return ops
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func has(m map[string]any, k string) bool {
	_, ok := m[k]
	return ok
}

func unionKeys(a, b map[string]any) []string {
	seen := map[string]bool{}
	var keys []string
	for _, m := range []map[string]any{a, b} {
		for k := range m {
			if !seen[k] {
				seen[k] = true
				keys = append(keys, k)
			}
		}
	}
	sort.Strings(keys)
	return keys
}
