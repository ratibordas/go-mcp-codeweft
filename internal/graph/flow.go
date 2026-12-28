package graph

import (
	"context"
	"path"
	"sort"
	"strings"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/next"
	"github.com/ratibordas/go-mcp-codeweft/internal/syntax"
	ts "github.com/tree-sitter/go-tree-sitter"
	python "github.com/tree-sitter/tree-sitter-python/bindings/go"
)

// FlowHints follows simple local definitions into call arguments and map
// lookups. Branches, aliasing and dynamic dispatch make these leads, not proof.
func (g *Graph) FlowHints(ctx context.Context, origin core.Candidate, depth int) []core.Candidate {
	queue := []core.Candidate{origin}
	if origin.Type == "file" {
		queue = nil
		for _, id := range g.idsByPath[origin.Path] {
			u := g.unitsByID[id]
			if u.Kind == "method" || u.Kind == "function" {
				c := candidate(u, "")
				for _, e := range g.out[id] {
					if e.Relation == "calls" && g.unitsByID[e.TargetID].Kind == "class" {
						c.Flow = "constructor"
						break
					}
				}
				queue = append(queue, c)
				if len(queue) == 32 {
					break
				}
			}
		}
	}
	sort.SliceStable(queue, func(i, j int) bool { return queue[i].Flow > queue[j].Flow })
	seen := map[string]bool{}
	var out []core.Candidate
	emitted := map[string]int{}
	remaining := 256 << 10
	for i := 0; i < len(queue) && i < 32 && len(out) < 12 && ctx.Err() == nil; i++ {
		src := queue[i]
		if seen[src.ID] || src.Hops >= depth || len(src.Content) > remaining {
			continue
		}
		seen[src.ID] = true
		remaining -= len(src.Content)
		for _, c := range g.traceBody(ctx, src) {
			if len(out) >= 12 {
				break
			}
			if c.ID == origin.ID {
				continue
			}
			c.Relation, c.Resolution, c.Direction, c.Hops = "data_flow", "inferred", Downstream, src.Hops+1
			if at, found := emitted[c.ID]; found {
				if c.Flow == "group_key" {
					out[at] = c
				}
				continue
			}
			emitted[c.ID] = len(out)
			out = append(out, c)
			if c.Flow == "receiver" {
				queue = append(queue, core.Candidate{})
				copy(queue[i+2:], queue[i+1:])
				queue[i+1] = c
			} else {
				queue = append(queue, c)
			}
		}
	}
	return out
}

func (g *Graph) traceBody(ctx context.Context, src core.Candidate) []core.Candidate {
	lang := next.Language(path.Ext(src.Path))
	if src.Language == "python" {
		lang = ts.NewLanguage(python.Language())
	}
	if lang == nil || len(src.Content) == 0 {
		return nil
	}
	p := ts.NewParser()
	defer p.Close()
	if p.SetLanguage(lang) != nil {
		return nil
	}
	body := []byte(src.Content)
	tree, err := syntax.Parse(ctx, p, body)
	if err != nil || tree == nil {
		return nil
	}
	defer tree.Close()
	text := func(n *ts.Node) string {
		if n == nil {
			return ""
		}
		return n.Utf8Text(body)
	}
	defs := map[string]core.Candidate{}
	var out []core.Candidate
	resolve := func(call *ts.Node) core.Candidate {
		fn := call.ChildByFieldName("function")
		if fn == nil {
			fn = call.ChildByFieldName("constructor")
		}
		name := text(fn)
		if base, method, ok := strings.Cut(name, "."); ok {
			if base == "self" || base == "this" {
				if k := strings.LastIndexByte(src.Symbol, '.'); k >= 0 {
					name = src.Symbol[:k+1] + method
				}
			} else if obj := defs[base]; obj.Type == "class" {
				name = obj.Symbol + "." + method
			} else {
				return core.Candidate{}
			}
		} else {
			for _, e := range g.out[src.ID] {
				u := g.unitsByID[e.TargetID]
				if e.Relation == "calls" && e.Resolution == "local" && e.StartLine == src.StartLine+uint32(call.StartPosition().Row) && u.Name == name {
					return candidate(u, "")
				}
			}
			if local, ok := g.Lookup(src.Path + "#" + name); ok {
				return local
			}
			return core.Candidate{}
		}
		hit, _ := g.Lookup(name)
		return hit
	}
	add := func(c core.Candidate, role string) {
		if c.ID == "" || len(out) >= 12 {
			return
		}
		c.Flow = role
		out = append(out, c)
	}
	isCall := func(n *ts.Node) bool {
		return n != nil && (n.Kind() == "call" || n.Kind() == "call_expression" || n.Kind() == "new_expression")
	}
	var walk func(*ts.Node, int)
	walk = func(n *ts.Node, level int) {
		if n == nil || level > 96 || len(out) >= 12 {
			return
		}
		switch n.Kind() {
		case "function_definition", "function_declaration", "method_definition", "arrow_function":
			if n.StartPosition().Row > 0 {
				return
			}
		case "assignment", "assignment_expression", "variable_declarator":
			left, right := n.ChildByFieldName("left"), n.ChildByFieldName("right")
			if n.Kind() == "variable_declarator" {
				left, right = n.ChildByFieldName("name"), n.ChildByFieldName("value")
			}
			if left != nil && left.Kind() == "identifier" {
				walk(right, level+1)
				k := text(left)
				value := defs[text(right)]
				if isCall(right) {
					value = resolve(right)
				}
				defs[k] = value
				return
			}
		case "subscript", "subscript_expression":
			index := n.ChildByFieldName("subscript")
			if index == nil {
				index = n.ChildByFieldName("index")
			}
			key := defs[text(index)]
			if isCall(index) {
				key = resolve(index)
			}
			add(key, "group_key")
		case "call", "call_expression":
			fn := text(n.ChildByFieldName("function"))
			args := n.ChildByFieldName("arguments")
			if args == nil {
				return
			}
			sink := resolve(n)
			for i := uint(0); i < args.NamedChildCount() && i < 16; i++ {
				arg := args.NamedChild(i)
				value := defs[text(arg)]
				if isCall(arg) {
					value = resolve(arg)
				}
				if value.ID != "" {
					if i == 0 && (strings.HasSuffix(fn, ".get") || strings.HasSuffix(fn, ".set") || strings.HasSuffix(fn, ".setdefault")) {
						add(value, "group_key")
					} else if sink.ID != "" {
						add(value, "returns_to:"+shortSymbol(sink.Symbol))
						add(sink, "receives_from:"+shortSymbol(value.Symbol))
					}
				}
			}
			if receiver, _, ok := strings.Cut(fn, "."); ok && defs[receiver].Type == "class" {
				add(sink, "receiver")
			}
		}
		for i := uint(0); i < n.NamedChildCount(); i++ {
			walk(n.NamedChild(i), level+1)
		}
	}
	walk(tree.RootNode(), 0)
	return out
}

func shortSymbol(s string) string { return s[strings.LastIndex(s, ".")+1:] }
