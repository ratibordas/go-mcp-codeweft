// Package next maps Next.js filenames to their public route symbols.
package next

import (
	"path"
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
