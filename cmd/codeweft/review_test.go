package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompareCommand(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pairs.json")
	if err := os.WriteFile(path, []byte(`[{"candidate":{"worker":{"input":1}}}]`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := runTo(t.Context(), []string{"compare", "--pairs", path}, &bytes.Buffer{}); err == nil {
		t.Fatal("incomplete worker counters silently counted as zero")
	}
	for _, tc := range []struct {
		worker   string
		complete bool
	}{{"null", false}, {`{"input":0,"cached":0,"output":0}`, true}} {
		pair := `[{"baseline":{"primary":{"input":100,"cached":10,"output":4},"worker":{"input":0,"cached":0,"output":0},"verified":true,"elapsed_ms":41,"score":{"passed":true},"evidence":["a"]},"candidate":{"primary":{"input":70,"cached":40,"output":5},"worker":` + tc.worker + `,"verified":true,"elapsed_ms":21,"score":{"passed":true},"evidence":["a"]}}]`
		if err := os.WriteFile(path, []byte(pair), 0600); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if err := runTo(t.Context(), []string{"compare", "--pairs", path}, &out); err != nil {
			t.Fatal(err)
		}
		var report struct {
			Savings   *float64 `json:"median_primary_input_savings_percent"`
			Candidate struct {
				Total *int `json:"hosted_tokens"`
			}
		}
		if err := json.Unmarshal(out.Bytes(), &report); err != nil {
			t.Fatal(err)
		}
		if tc.complete {
			if report.Savings == nil || *report.Savings != 30 || report.Candidate.Total == nil || *report.Candidate.Total != 75 {
				t.Errorf("complete report %s", out.String())
			}
		} else if report.Savings != nil || report.Candidate.Total != nil {
			t.Errorf("unknown worker %s", out.String())
		}
	}
}

func TestOfflineSpecCommand(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CODEWEFT_MODE", "rerank")
	t.Setenv("CODEWEFT_CHAT_PROVIDER", "unavailable")
	t.Setenv("CODEWEFT_CLICKHOUSE_DSN", "unreachable")
	template, evidence := filepath.Join(root, "proposal.md"), filepath.Join(root, "manual.json")
	for p, content := range map[string]string{
		template:                          "# Custom layout\n\nKeep the HTTP response unchanged.\n",
		evidence:                          `{"evidence":[{"type":"code","path":"service.go","symbol":"Confirm","start_line":1,"end_line":1}]}`,
		filepath.Join(root, "service.go"): "package api; func Confirm() {}",
	} {
		if err := os.WriteFile(p, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	args := []string{"spec", "--project", root, "--proposal", template, "--evidence", evidence}
	if err := runTo(t.Context(), args, &out); err == nil {
		t.Fatal("accepted unattributed citations")
	}
	if err := runTo(t.Context(), append(args, "--manual"), &out); err != nil || !strings.Contains(out.String(), "Manual fallback") || !strings.Contains(out.String(), "service.go:1-1") || !strings.HasPrefix(out.String(), "# Custom layout") {
		t.Fatalf("%s %v", out.String(), err)
	}
}
