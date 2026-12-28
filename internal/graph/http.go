package graph

import (
	"regexp"
	"strings"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
)

// These are navigation hints from declaration text. Never publish them as
// executable calls or reclassify an operator mapping as a parsed contract.
type Operation struct{ Method, Path, Handler string }
type httpIndex struct {
	clients, servers map[string][]string
	byID             map[string][]string
}

var (
	templatePart = regexp.MustCompile(`\$\{[a-zA-Z_$][\w.$]*\}|\{[\w-]+\}|\[[\w-]+\]|<[\w:]+>`)
	pathShape    = regexp.MustCompile(`^/(?:[\w.-]+|\{\})(?:/(?:[\w.-]+|\{\}))*$`)
	registration = regexp.MustCompile(`(?m)^\s*\w+\.register\(\s*r?["']([\w/-]+)["']\s*,\s*(\w+)\b`)
	action       = regexp.MustCompile(`(?ms)^\s*@(?:\w+\.)?action\((.{1,700}?)\)\s*(?:async\s+)?def\s+(\w+)\(`)
	methods      = regexp.MustCompile(`(?i)methods\s*=\s*\[([^\]]+)\]`)
	urlPath      = regexp.MustCompile(`url_path\s*=\s*r?['"]([^'"]+)['"]`)
	variable     = regexp.MustCompile("(?m)\\bconst\\s+(\\w+)\\s*=\\s*['\"\x60](/[^'\"\x60\\n]+)['\"\x60]")
	request      = regexp.MustCompile("(?i)\\b(fetch|[\\w$]+\\.(?:get|post|put|delete|patch))(?:<[^;\\n]{1,120}>)?\\s*\\(\\s*(?:['\"\x60](/[^'\"\x60\\n]+)['\"\x60]|(\\w+)\\b)")
	fetchMethod  = regexp.MustCompile(`(?i)\bmethod\s*:\s*["']([a-z]+)["']`)
)

func operation(method, p string) string {
	p, _, _ = strings.Cut(p, "?")
	p = templatePart.ReplaceAllString(strings.TrimSuffix(p, "/"), "{}")
	if len(p) > 512 || !pathShape.MatchString(p) || strings.Contains(p, "/..") {
		return ""
	}
	return strings.ToUpper(method) + " " + p
}

func clientOps(body string) []string {
	vars := map[string]string{}
	for _, v := range variable.FindAllStringSubmatch(body, 32) {
		vars[v[1]] = v[2]
	}
	var result []string
	for _, loc := range request.FindAllStringSubmatchIndex(body, 16) {
		tail := strings.TrimSpace(body[loc[1]:])
		if len(tail) == 0 || (tail[0] != ')' && tail[0] != ',') {
			continue
		}
		method := body[loc[2]:loc[3]]
		p := ""
		if loc[4] >= 0 {
			p = body[loc[4]:loc[5]]
		} else {
			p = vars[body[loc[6]:loc[7]]]
		}
		if method == "fetch" {
			opts, _, _ := strings.Cut(body[loc[1]:], ")")
			method = "GET"
			if strings.Contains(opts, ",") {
				m := fetchMethod.FindStringSubmatch(opts)
				if m == nil {
					continue
				}
				method = m[1]
			}
		} else {
			_, method, _ = strings.Cut(method, ".")
		}
		if key := operation(method, p); key != "" {
			result = append(result, key)
		}
	}
	return result
}

func (g *Graph) buildHTTP() {
	g.httpSources = map[string][]string{}
	h := httpIndex{map[string][]string{}, map[string][]string{}, map[string][]string{}}
	add := func(index map[string][]string, key, id string) {
		if key == "" || id == "" {
			return
		}
		index[key] = append(index[key], id)
		h.byID[id] = append(h.byID[id], key)
	}
	for _, id := range g.order {
		u := g.unitsByID[id]
		switch {
		case u.Kind == "route" && strings.ContainsAny(u.Name, "[{<"):
			method, p, _ := strings.Cut(u.Name, " ")
			add(h.servers, operation(method, p), id)
		case (u.Language == "typescript" || u.Language == "javascript") && (u.Kind == "function" || u.Kind == "method") && len(u.Source) <= 65536:
			for _, key := range clientOps(u.Source) {
				add(h.clients, key, id)
			}
		case u.Language == "python" && u.Kind == "file" && len(u.Source) <= 1<<20 && strings.Contains(u.Source, ".register("):
			for _, reg := range registration.FindAllStringSubmatch(u.Source, 128) {
				class, ok := g.Lookup(reg[2])
				if !ok || class.Type != "class" || len(class.Content) > 131072 {
					continue
				}
				prefix := "/" + strings.Trim(reg[1], "/")
				bind := func(method, p, name string) {
					handler, ok := g.Lookup(class.Symbol + "." + name)
					if !ok || handler.Type != "method" || handler.Path != class.Path {
						return
					}
					key := operation(method, p)
					if key == "" {
						return
					}
					add(h.servers, key, handler.ID)
					g.httpSources[handler.ID] = append(g.httpSources[handler.ID], id)
				}
				bind("GET", prefix, "list")
				bind("POST", prefix, "create")
				for _, a := range action.FindAllStringSubmatch(class.Content, 64) {
					tail := a[2]
					if part := urlPath.FindStringSubmatch(a[1]); part != nil {
						tail = part[1]
						if strings.HasPrefix(tail, "(?P<") && strings.HasSuffix(tail, ")") {
							tail = "{}"
						}
					}
					p := prefix
					opts := strings.ReplaceAll(a[1], " ", "")
					if strings.Contains(opts, "detail=True") {
						p += "/{}"
					} else if !strings.Contains(opts, "detail=False") {
						continue
					}
					verbs := "'GET'"
					if m := methods.FindStringSubmatch(a[1]); m != nil {
						verbs = m[1]
					} else if strings.Contains(opts, "methods=") {
						continue
					}
					for _, v := range strings.Split(verbs, ",") {
						if v = strings.Trim(v, " '\"\n\t"); v != "" {
							bind(v, p+"/"+tail, a[2])
						}
					}
				}
			}
		}
	}
	g.http = h
}

// InferHTTP joins only the two selected graphs. DRF routers can be mounted
// below a prefix unknown to the repository. Require a unique suffix match.
func (g *Graph) InferHTTP(peer *Graph, origin core.Candidate, direction string, downstream, upstream []Operation) []core.Candidate {
	g.httpOnce.Do(g.buildHTTP)
	peer.httpOnce.Do(peer.buildHTTP)
	var result []core.Candidate
	emit := func(id, dir string) {
		if len(result) >= 12 {
			return
		}
		c := candidate(peer.unitsByID[id], "http_candidate")
		c.Direction, c.Resolution = dir, "inferred"
		result = append(result, c)
	}
	owns := func(id string) bool {
		return id == origin.ID || origin.Type == "file" && g.unitsByID[id].Path == origin.Path
	}
	link := func(client, server *Graph, dir string, ops []Operation) {
		// The reverse path can only resolve a server declaration. Avoid
		// enumerating every client URL for ordinary workflow nodes.
		if origin.Type != "file" && len(g.http.byID[origin.ID]) == 0 && (dir == Downstream || len(ops) == 0) {
			return
		}
		byKey := map[string][]string{}
		for _, op := range ops {
			key := operation(op.Method, op.Path)
			byKey[key] = append(byKey[key], op.Handler)
		}
		keys := []string{}
		if dir == Downstream {
			starts := []string{origin.ID}
			if origin.Type == "file" {
				starts = g.idsByPath[origin.Path]
			}
			for _, id := range starts {
				keys = append(keys, g.http.byID[id]...)
			}
		} else {
			for k := range client.http.clients {
				keys = append(keys, k)
			}
		}
		for _, key := range uniqueSorted(keys) {
			if len(result) >= 12 {
				break
			}
			targets := server.http.servers[key]
			for _, name := range byKey[key] {
				if handler, ok := server.Lookup(name); ok && (handler.Type == "function" || handler.Type == "method") {
					targets = append([]string{handler.ID}, targets...)
				}
			}
			if len(targets) == 0 {
				verb, p, _ := strings.Cut(key, " ")
				for len(p) > 1 {
					_, rest, ok := strings.Cut(p[1:], "/")
					if !ok {
						break
					}
					p = "/" + rest
					if p == "/{}" {
						break
					}
					for _, id := range server.http.servers[verb+" "+p] {
						if len(server.httpSources[id]) > 0 {
							targets = append(targets, id)
						}
					}
					if len(targets) > 0 {
						break
					}
				}
			}
			ids := uniqueSorted(targets)
			if len(ids) != 1 {
				continue
			}
			for _, id := range client.http.clients[key] {
				if len(result) >= 12 {
					return
				}
				if dir == Downstream && owns(id) {
					emit(ids[0], dir)
				}
				if dir == Upstream && owns(ids[0]) {
					emit(id, dir)
				}
			}
		}
	}
	if direction != Upstream {
		link(g, peer, Downstream, downstream)
	}
	if direction != Downstream {
		link(peer, g, Upstream, upstream)
	}
	return result
}

func (g *Graph) CheckHTTPSource(id string, check func(string, string) bool) bool {
	g.httpOnce.Do(g.buildHTTP)
	for _, dep := range g.httpSources[id] {
		u := g.unitsByID[dep]
		if !check(u.Path, u.FileHash) {
			return false
		}
	}
	return true
}
