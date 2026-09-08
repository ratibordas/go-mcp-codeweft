package agent

import "encoding/json"

const locationSchema = `{"type":"object","additionalProperties":false,"required":["path","start_line","end_line"],"properties":{"path":{"type":"string"},"symbol":{"type":"string"},"relation":{"type":"string"},"start_line":{"type":"integer","minimum":1},"end_line":{"type":"integer","minimum":1}}}`

var (
	searchCommand = command{
		name:         "search_context",
		instructions: "Investigate the request and return the smallest sufficient set of current code and documentation locations. Use documentation search for prose questions and graph tools for relationships. Submit evidence only; the server creates the summary. Include exact quotes only for Markdown evidence.",
		submitSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["evidence"],"properties":{"evidence":{"type":"array","items":{"type":"object","additionalProperties":false,"required":["path","start_line","end_line"],"properties":{"path":{"type":"string"},"symbol":{"type":"string"},"relation":{"type":"string"},"start_line":{"type":"integer","minimum":1},"end_line":{"type":"integer","minimum":1},"quote":{"type":"string"}}}}}}`),
	}
	impactCommand = command{
		name:         "impact_analysis",
		instructions: "Investigate change impact for the requested symbol or path. Use graph traversal, targeted searches, and exact reads as needed. Return origin as one location object and matches as location objects. Return only concrete symbols and short observed relations, never package or whole-file nodes.",
		submitSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["origin","matches"],"properties":{"origin":` + locationSchema + `,"matches":{"type":"array","items":` + locationSchema + `}}}`),
	}
	refreshCommand = command{
		name:         "refresh_index",
		instructions: "Control the requested index refresh. Inspect status, run the requested refresh, and verify the resulting status. Submit only after observing the refresh result.",
		submitSchema: json.RawMessage(`{"type":"object","additionalProperties":false}`),
	}
	statusCommand = command{
		name:         "index_status",
		instructions: "Inspect the current index status and submit it. Start recovery only when the status observation shows that the initial index never completed or an interrupted run requires recovery.",
		submitSchema: json.RawMessage(`{"type":"object","additionalProperties":false}`),
	}
)
