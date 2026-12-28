package app

import (
	"errors"
	"github.com/ratibordas/go-mcp-codeweft/internal/graph"
	"gopkg.in/yaml.v3"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Only the operator can supply a local contract. Never resolve external refs.
func loadOperations(file string) ([]graph.Operation, error) {
	info, err := os.Lstat(file)
	if err != nil || !filepath.IsAbs(file) || !info.Mode().IsRegular() || info.Size() > 4<<20 {
		return nil, errors.New("expected absolute regular OpenAPI file up to 4 MiB")
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var spec struct {
		OpenAPI string                          `yaml:"openapi"`
		Paths   map[string]map[string]yaml.Node `yaml:"paths"`
	}
	if err := yaml.NewDecoder(io.LimitReader(f, 4<<20)).Decode(&spec); err != nil || !strings.HasPrefix(spec.OpenAPI, "3.") {
		return nil, errors.New("expected OpenAPI 3 JSON or YAML")
	}
	var result []graph.Operation
	for path, methods := range spec.Paths {
		for verb, node := range methods {
			switch verb {
			case "get", "put", "patch", "post", "delete":
			default:
				continue
			}
			var op struct {
				ID string `yaml:"operationId"`
			}
			if node.Decode(&op) != nil || op.ID == "" {
				continue
			}
			if len(result) >= 2048 {
				return nil, errors.New("too many OpenAPI operations")
			}
			result = append(result, graph.Operation{Method: verb, Path: path, Handler: op.ID})
		}
	}
	return result, nil
}
