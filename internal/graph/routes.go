package graph

import "strings"

// Index the static and parameter segments once per active graph. Literal
// requests then visit only matching prefixes, with static routes first.
type nextRoutes struct {
	children map[string]*nextRoutes
	methods  map[string]string
}

func (r *nextRoutes) add(symbol, id string) {
	method, path, _ := strings.Cut(symbol, "/")
	for path != "" {
		part, rest, _ := strings.Cut(path, "/")
		path = rest
		switch {
		case strings.HasPrefix(part, "[[...") && strings.HasSuffix(part, "]]"):
			part = "[[...]]"
		case strings.HasPrefix(part, "[...") && strings.HasSuffix(part, "]"):
			part = "[...]"
		case strings.HasPrefix(part, "[") && strings.HasSuffix(part, "]"):
			part = "[]"
		}
		if r.children == nil {
			r.children = map[string]*nextRoutes{}
		}
		if r.children[part] == nil {
			r.children[part] = &nextRoutes{}
		}
		r = r.children[part]
	}
	if r.methods == nil {
		r.methods = map[string]string{}
	}
	method = strings.TrimSpace(method)
	if _, conflict := r.methods[method]; conflict {
		id = "" // Different registrations share this URL shape and method.
	}
	r.methods[method] = id
}

func (r *nextRoutes) match(symbol string) string {
	method, path, ok := strings.Cut(symbol, " /")
	if !ok {
		return ""
	}
	// Resolve the most specific path before checking its HTTP method.
	methods := r.lookup(path)
	if id, ok := methods[method]; ok {
		return id
	}
	return methods[""] // method-neutral Pages API
}

func (r *nextRoutes) lookup(path string) map[string]string {
	if r == nil {
		return nil
	}
	if path == "" {
		if r.methods != nil {
			return r.methods
		}
	} else {
		part, rest, _ := strings.Cut(path, "/")
		if hit := r.children[part].lookup(rest); hit != nil {
			return hit
		}
		if part != "[]" {
			if hit := r.children["[]"].lookup(rest); hit != nil {
				return hit
			}
		}
		if catch := r.children["[...]"]; catch != nil {
			return catch.methods
		}
	}
	if optional := r.children["[[...]]"]; optional != nil {
		return optional.methods
	}
	return nil
}
