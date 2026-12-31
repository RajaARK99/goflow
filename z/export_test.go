package z

// For tests outside the package.

func TagNodes() []*node {
	return []*node{String().n, Int().n, Number().n, Bool().n, Array(String()).n}
}

func ApplyTag(n *node, tag string) (*node, error) { return applyTag(n, tag) }
