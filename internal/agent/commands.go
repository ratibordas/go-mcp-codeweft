package agent

import "encoding/json"

var changeSetCoverage = []string{"route", "controller", "controller_interface", "service", "repository", "repository_interface", "dto", "domain", "tests", "mocks", "wiring"}

var changeSetSubmitSchema = json.RawMessage(`{"type":"object","additionalProperties":false,"required":["coverage"],"properties":{"coverage":{"type":"object","additionalProperties":false,"required":["route","controller","controller_interface","service","repository","repository_interface","dto","domain","tests","mocks","wiring"],"properties":{"route":{"type":"array","minItems":1,"items":{"type":"string","pattern":"^L[1-9][0-9]*$"}},"controller":{"type":"array","minItems":1,"items":{"type":"string","pattern":"^L[1-9][0-9]*$"}},"controller_interface":{"type":"array","minItems":1,"items":{"type":"string","pattern":"^L[1-9][0-9]*$"}},"service":{"type":"array","minItems":1,"items":{"type":"string","pattern":"^L[1-9][0-9]*$"}},"repository":{"type":"array","minItems":1,"items":{"type":"string","pattern":"^L[1-9][0-9]*$"}},"repository_interface":{"type":"array","minItems":1,"items":{"type":"string","pattern":"^L[1-9][0-9]*$"}},"dto":{"type":"array","minItems":3,"items":{"type":"string","pattern":"^L[1-9][0-9]*$"}},"domain":{"type":"array","minItems":2,"items":{"type":"string","pattern":"^L[1-9][0-9]*$"}},"tests":{"type":"array","minItems":1,"items":{"type":"string","pattern":"^L[1-9][0-9]*$"}},"mocks":{"type":"array","minItems":1,"items":{"type":"string","pattern":"^L[1-9][0-9]*$"}},"wiring":{"type":"array","minItems":1,"items":{"type":"string","pattern":"^L[1-9][0-9]*$"}}}}}}`)

var (
	searchCommand = command{
		name:         "search_context",
		instructions: "Investigate the request and return the smallest sufficient set of current code and documentation locations. For an implementation or change-set request, trace the analogous flow and check route or entrypoint, handler or controller, interfaces, service, repository, DTO and domain types or constants, tests, generated mocks, construction or dependency wiring, and migrations when relevant. You have three investigation turns. In the first turn, batch narrow searches for all four groups: analogous runtime flow and DTOs; exact interfaces and constants; tests and generated mocks; application wiring and migrations. Use later turns only for missing coverage or graph relationships. Use documentation search only for requested prose or project documentation. Submit every relevant observed ref in locations. Add quote only when the ref is Markdown, using exact text from its content. Never copy paths, line ranges, symbols, or code into submit_result. The server resolves refs and creates the summary.",
		submitSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["locations"],"properties":{"locations":{"type":"array","items":{"type":"object","additionalProperties":false,"required":["ref"],"properties":{"ref":{"type":"string","pattern":"^L[1-9][0-9]*$"},"quote":{"type":"string"}}}}}}`),
		turnGuidance: []string{
			"Fill any missing interface, constant, test, generated mock, application wiring, or migration coverage now. For Go wiring, search cmd app main plus the exact service and repository names.",
			"This is the last investigation turn. Search only still-missing requested categories. If no analogous test exists, select the target test file's setup symbol rather than an unrelated test.",
		},
	}
	impactCommand = command{
		name:         "impact_analysis",
		instructions: "Investigate change impact for the requested symbol or path. You have three investigation turns. Start with graph traversal and parallel searches for interface implementations and callers, tests, generated mocks, application wiring, routes or entrypoints, and persistence or migrations. Use later turns only for missing coverage. Before submitting, explicitly check controller interfaces, the nearest same-feature test file, the concrete generated mock method, dependency wiring, and relevant domain constants. Submit the exact observed origin_ref and every verified relevant match_ref, excluding origin itself. Never copy paths, line ranges, symbols, or code into submit_result. Exclude packages, whole files, structural containers, generated mock expecter/call helpers, and unrelated adjacent symbols.",
		submitSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["origin_ref","match_refs"],"properties":{"origin_ref":{"type":"string","pattern":"^L[1-9][0-9]*$"},"match_refs":{"type":"array","items":{"type":"string","pattern":"^L[1-9][0-9]*$"}}}}`),
		turnGuidance: []string{
			"Fill missing interface dispatch, implementations, callers, tests, generated mocks, application wiring, routes, or persistence now.",
			"This is the last investigation turn. Search only still-missing requested categories.",
		},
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

func strictChangeSetCommand(question string) command {
	cmd := searchCommand
	if !strictChangeSetRequested(question) {
		return cmd
	}
	cmd.instructions += " The request explicitly requires a complete endpoint change set. The final coverage object must select distinct observed refs for every required layer; dto needs request, item, and response refs, and domain needs the model and success constant."
	cmd.submitSchema = changeSetSubmitSchema
	cmd.strictCoverage = true
	return cmd
}
