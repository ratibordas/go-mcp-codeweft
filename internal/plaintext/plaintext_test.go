package plaintext

import "testing"

func TestParseReturnsSearchableLineAwareChunks(t *testing.T) {
	chunks := Parse("db/001.sql", []byte("CREATE TABLE webhooks (\n  id bigint\n);\n"), "hash")
	if len(chunks) != 1 {
		t.Fatalf("chunks = %+v", chunks)
	}
	chunk := chunks[0]
	if chunk.Path != "db/001.sql" || chunk.Extension != ".sql" || chunk.StartLine != 1 || chunk.EndLine != 3 || chunk.Content == "" || chunk.SearchText == "" || chunk.FileHash != "hash" {
		t.Fatalf("chunk = %+v", chunk)
	}
}
