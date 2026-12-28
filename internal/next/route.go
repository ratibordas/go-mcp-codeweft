// Package next maps Next.js filenames to their public route symbols.
package next

import (
	"path"
	"regexp"
	"strings"
)

// App handlers export HTTP methods. Page components and Pages API handlers
// use a default export. Pages API dispatches internally, so keep its URL bare.
func Path(file string) (url string, methods bool) {
	ext := path.Ext(file)
	switch ext {
	case ".js", ".ts", ".jsx", ".tsx":
	default:
		return "", false
	}
	name := strings.TrimPrefix(strings.TrimSuffix(file, ext), "src/")
	if path, ok := strings.CutPrefix(name, "pages/"); ok {
		switch path {
		case "_app", "_document", "_error":
			return "", false
		}
		path = strings.TrimSuffix("/"+path, "/index")
		if strings.HasPrefix(name, "pages/api/") {
			return path, false
		}
		return "GET /" + strings.TrimPrefix(path, "/"), false
	}
	if !strings.HasPrefix(name, "app/") {
		return "", false
	}
	parts := strings.Split(name, "/")
	last := parts[len(parts)-1]
	if last != "route" && last != "page" {
		return "", false
	}
	var segments []string
	for _, segment := range parts[1 : len(parts)-1] {
		if strings.HasPrefix(segment, "(") && strings.HasSuffix(segment, ")") {
			continue
		}
		if strings.HasPrefix(segment, "_") || strings.HasPrefix(segment, "(") || strings.HasPrefix(segment, "@") {
			return "", false
		}
		segments = append(segments, segment)
	}
	url = "/" + strings.Join(segments, "/")
	if last == "page" {
		return "GET " + url, false
	}
	return url, true
}

func Method(name string) bool {
	switch name {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "HEAD":
		return true
	}
	return false
}

var declaration = regexp.MustCompile(`(?m)^\s*export\s+(?:async\s+)?(?:function|const|let|var)\s+(\w+)`)
var exportedList = regexp.MustCompile(`(?m)^\s*export\s*\{([^}]*)\}`)
var defaultExport = regexp.MustCompile(`(?m)^\s*export\s+default\b`)

// MatchesExport checks the public binding, so a method mentioned in the
// handler body does not count as another registration.
func MatchesExport(body, name string) bool {
	if name == "default" && defaultExport.MatchString(body) {
		return true
	}
	for _, match := range declaration.FindAllStringSubmatch(body, -1) {
		if match[1] == name {
			return true
		}
	}
	for _, list := range exportedList.FindAllStringSubmatch(body, -1) {
		for spec := range strings.SplitSeq(list[1], ",") {
			fields := strings.Fields(spec)
			if len(fields) == 1 && fields[0] == name || len(fields) == 3 && fields[1] == "as" && fields[2] == name {
				return true
			}
		}
	}
	return false
}
