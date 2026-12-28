package main

import (
	"github.com/ratibordas/go-mcp-codeweft/internal/app"
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"testing"
)

func TestBriefReservesRoomForDownstreamRisks(t *testing.T) {
	ranked := make([]core.Candidate, 14)
	ranked[13].Direction = "upstream"
	got := selectBrief(ranked)
	if len(got) != 10 || got[0].Direction != "upstream" {
		t.Fatal(got)
	}
}

func TestBriefPinsOriginsAndSeparatesRepositories(t *testing.T) {
	origin := core.Candidate{RepositoryID: "api", Path: "a.ts", Symbol: "read", FileHash: "private"}
	peer := origin
	peer.RepositoryID = "web"
	peer.Resolution = "contract"
	peer.Relation = "fetches"
	anchors, pool := briefCandidates(app.Snapshot{Decisions: []app.Trace{{Origin: origin, Related: []core.Candidate{origin, peer}}}, Evidence: []core.Evidence{{RepositoryID: "web", Path: "a.ts", Symbol: "read", Quote: "private"}}})
	if len(anchors) != 1 || len(pool) != 1 || pool[0].RepositoryID != "web" || pool[0].Ref != "R1" || pool[0].FileHash != "" || anchors[0].FileHash != "" || pool[0].Relation != "fetches (read)" {
		t.Fatal(anchors, pool)
	}
}
