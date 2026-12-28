package syntax

import (
	"bytes"
	"context"
	"testing"

	ts "github.com/tree-sitter/go-tree-sitter"
	python "github.com/tree-sitter/tree-sitter-python/bindings/go"
)

type cancelDuringRead struct {
	context.Context
	cancel    context.CancelFunc
	remaining int
}

func (c *cancelDuringRead) Err() error {
	c.remaining--
	if c.remaining == 0 {
		c.cancel()
	}
	return c.Context.Err()
}

func TestParseCancellation(t *testing.T) {
	src := bytes.Repeat([]byte("x = 'длинная строка'\n"), 500)
	for _, after := range []int{1, 2} {
		p := ts.NewParser()
		if err := p.SetLanguage(ts.NewLanguage(python.Language())); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		tree, err := Parse(&cancelDuringRead{ctx, cancel, after}, p, src)
		cancel()
		p.Close()
		if tree != nil || err != context.Canceled {
			t.Fatalf("on context check %d got %v, %v", after, tree, err)
		}
	}
	for i := range 100 {
		p := ts.NewParser()
		if err := p.SetLanguage(ts.NewLanguage(python.Language())); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		body := src
		if i > 0 {
			body = []byte("a = 1\n")
		}
		tree, err := Parse(ctx, p, body)
		if err != nil || tree == nil || tree.RootNode().HasError() || int(tree.RootNode().EndByte()) != len(body) {
			t.Fatalf("incomplete parse at %d: %v", i, err)
		}
		tree.Close()
		p.Close()
		cancel()
	}
}
