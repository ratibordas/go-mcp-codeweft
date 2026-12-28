// Package syntax shares cancellable tree-sitter input across source readers.
package syntax

import (
	"context"

	ts "github.com/tree-sitter/go-tree-sitter"
)

// Parse polls cancellation synchronously. The deprecated ParseCtx can write
// through the parser's cancellation flag after the caller has closed it.
func Parse(ctx context.Context, p *ts.Parser, src []byte) (*ts.Tree, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Treat a bounded source as one input. Changing EOF mid-parse is unsafe
	// when the lexer backtracks. Discard work if canceled while in C.
	tree := p.Parse(src, nil)
	if err := ctx.Err(); err != nil {
		if tree != nil {
			tree.Close()
		}
		return nil, err
	}
	return tree, nil
}
