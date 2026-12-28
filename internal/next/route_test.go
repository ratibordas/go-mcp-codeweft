package next

import "testing"

func TestVerifyExportStatement(t *testing.T) {
	lines := []string{"/*", "export function GET() {}", "*/", "export {", " read as /* alias */ POST", "}", "export default function GET(){}"}
	for _, c := range []struct {
		name       string
		start, end uint32
		want       bool
	}{{"GET", 2, 2, false}, {"POST", 4, 6, true}, {"POST", 5, 5, false}, {"GET", 7, 7, false}, {"default", 7, 7, true}} {
		if MatchesExport("app/route.ts", lines, c.start, c.end, c.name) != c.want {
			t.Error(c)
		}
	}
}
