package plaintext

import (
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
)

func Parse(path string, data []byte, fileHash string) []core.DocChunk {
	content := strings.ReplaceAll(strings.ReplaceAll(string(data), "\r\n", "\n"), "\r", "\n")
	if strings.TrimSpace(content) == "" {
		return nil
	}
	endLine := strings.Count(content, "\n") + 1
	if strings.HasSuffix(content, "\n") {
		endLine--
	}
	chunkHash := fmt.Sprintf("%x", sha256.Sum256([]byte(content)))
	id := fmt.Sprintf("%x", sha256.Sum256([]byte(path+"\x00"+chunkHash)))
	return []core.DocChunk{{
		ID: id, Path: path, Extension: filepath.Ext(path), Content: content,
		SearchText: strings.ToLower(path + " " + content), ChunkHash: chunkHash, FileHash: fileHash,
		StartLine: 1, EndLine: uint32(endLine),
	}}
}
