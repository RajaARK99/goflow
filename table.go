package goflow

import "github.com/RajaARK99/goflow/internal/route"

// RouteInfo describes a registered route.
type RouteInfo struct {
	Method  string
	Pattern string
}

// Diagnostic is a finding that does not prevent the router from serving.
type Diagnostic struct {
	Code    string
	Route   string
	Message string
}

// table is the compiled router. It is never modified once published.
type table struct {
	methods   []methodTree
	info      []RouteInfo
	unmatched HandlerFunc // chain for 404, 405, and automatic OPTIONS
	broken    bool
	document  *apiDocument // nil without WithOpenAPI
}

type methodTree struct {
	method string
	tree   *route.Tree[compiled]
}

type compiled struct {
	pattern string
	names   []string
	maxBody int64
	handler HandlerFunc
	label   string // for error messages
}

func (t *table) tree(method string) *route.Tree[compiled] {
	for i := range t.methods {
		if t.methods[i].method == method {
			return t.methods[i].tree
		}
	}
	return nil
}
