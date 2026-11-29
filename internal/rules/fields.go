package rules

import "sort"

// FieldSpec says which operators a condition field takes and whether its value
// is a number. The window builds its rule rows from this list.
type FieldSpec struct {
	Name    string   `json:"name"`
	Ops     []string `json:"ops"`
	Numeric bool     `json:"numeric"`
}

// Fields lists every field a condition may use, in display order.
func Fields() []FieldSpec {
	strOps := []string{"is", "is_not", "contains", "not_contains"}
	var out []FieldSpec
	seen := map[string]bool{}
	// The usual ones first, then the rest alphabetically.
	for _, n := range []string{"artist", "album", "title", "genre", "albumartist", "format", "path"} {
		if stringFields[n] != nil {
			out = append(out, FieldSpec{Name: n, Ops: strOps})
			seen[n] = true
		}
	}
	var rest []string
	for n := range stringFields {
		if !seen[n] {
			rest = append(rest, n)
		}
	}
	sort.Strings(rest)
	for _, n := range rest {
		out = append(out, FieldSpec{Name: n, Ops: strOps})
	}
	return append(out,
		FieldSpec{Name: "year", Ops: []string{"is", "gte", "lte"}, Numeric: true},
		FieldSpec{Name: "added", Ops: []string{"within_days"}, Numeric: true},
	)
}
