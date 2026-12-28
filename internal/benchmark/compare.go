package benchmark

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
)

// Input includes cached tokens. Omitted primary/worker usage is unknown.
// Supply an explicit zero for a worker known not to have run.
type Usage struct {
	Input  int `json:"input"`
	Cached int `json:"cached"`
	Output int `json:"output"`
}

// Missing counters must not turn unknown worker usage into a free run.
func (u *Usage) UnmarshalJSON(data []byte) error {
	var counters struct{ Input, Cached, Output *int }
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&counters); err != nil {
		return err
	}
	if counters.Input == nil || counters.Cached == nil || counters.Output == nil {
		return errors.New("provide input, cached and output or use null for unknown hosted usage")
	}
	*u = Usage{Input: *counters.Input, Cached: *counters.Cached, Output: *counters.Output}
	return nil
}

func (u *Usage) add(v Usage) {
	u.Input += v.Input
	u.Cached += v.Cached
	u.Output += v.Output
}

// Sample includes recovery, follow-up reads and the final deliverable.
// Verified is an independent review of the deliverable against the frozen rubric.
type Sample struct {
	Primary   *Usage   `json:"primary"`
	Worker    *Usage   `json:"worker"`
	Local     Usage    `json:"local"`
	ElapsedMS float64  `json:"elapsed_ms"`
	Verified  bool     `json:"verified"`
	Score     Score    `json:"score"`
	Evidence  []string `json:"evidence"`
}

type Pair struct {
	Baseline  Sample `json:"baseline"`
	Candidate Sample `json:"candidate"`
}

type Summary struct {
	Samples              int     `json:"samples"`
	Failures             int     `json:"failures"`
	MedianMS             float64 `json:"median_ms"`
	P95MS                float64 `json:"p95_ms"`
	DistinctEvidenceSets int     `json:"distinct_evidence_sets"`
	Primary              *Usage  `json:"primary"`
	Worker               *Usage  `json:"worker"`
	Local                Usage   `json:"local"`
	HostedTokens         *int    `json:"hosted_tokens"`
}

type Comparison struct {
	Baseline             Summary  `json:"baseline"`
	Candidate            Summary  `json:"candidate"`
	MedianSavingsPercent *float64 `json:"median_primary_input_savings_percent"`
}

func median(values []float64) float64 {
	slices.Sort(values)
	return (values[(len(values)-1)/2] + values[len(values)/2]) / 2
}

func summarize(samples []Sample) Summary {
	s := Summary{Samples: len(samples), Primary: &Usage{}, Worker: &Usage{}}
	if len(samples) == 0 {
		return Summary{}
	}
	sets := make(map[string]bool)
	latency := make([]float64, 0, len(samples))
	for _, r := range samples {
		if !r.Score.Passed || !r.Score.complete() || !r.Verified || len(r.Evidence) == 0 || r.ElapsedMS < 0 {
			s.Failures++
		}
		latency = append(latency, r.ElapsedMS)
		ids := slices.Clone(r.Evidence)
		slices.Sort(ids)
		key, _ := json.Marshal(slices.Compact(ids))
		sets[string(key)] = true
		s.Local.add(r.Local)
		accumulate := func(total **Usage, u *Usage) {
			if u == nil || u.Input < 0 || u.Output < 0 || u.Cached < 0 || u.Cached > u.Input {
				*total = nil
				return
			}
			if *total != nil {
				(*total).add(*u)
			}
		}
		accumulate(&s.Primary, r.Primary)
		accumulate(&s.Worker, r.Worker)
	}
	s.DistinctEvidenceSets = len(sets)
	s.MedianMS = median(latency)
	s.P95MS = latency[(95*len(latency)+99)/100-1]
	if s.Primary != nil && s.Worker != nil {
		total := s.Primary.Input + s.Primary.Output + s.Worker.Input + s.Worker.Output
		s.HostedTokens = &total
	}
	return s
}

// Compare one matched task, mode and cache regime at a time. Never discard failed runs.
func Compare(pairs []Pair) Comparison {
	var base, candidate []Sample
	for _, p := range pairs {
		base = append(base, p.Baseline)
		candidate = append(candidate, p.Candidate)
	}
	report := Comparison{Baseline: summarize(base), Candidate: summarize(candidate)}
	if report.Baseline.Failures+report.Candidate.Failures != 0 || report.Baseline.HostedTokens == nil || report.Candidate.HostedTokens == nil {
		return report
	}
	var savings []float64
	for _, p := range pairs {
		a, b := p.Baseline.Primary.Input, p.Candidate.Primary.Input
		if a <= 0 || b <= 0 {
			return report
		}
		savings = append(savings, 100*float64(a-b)/float64(a))
	}
	value := median(savings)
	report.MedianSavingsPercent = &value
	return report
}
