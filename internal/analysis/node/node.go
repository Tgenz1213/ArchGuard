package node

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
)

type Kind int

const (
	KindUnavailable Kind = iota
	KindPreconditionNotMet
)

func (k Kind) String() string {
	if k == KindPreconditionNotMet {
		return "precondition_not_met"
	}

	return "unavailable"
}

func (k Kind) MarshalText() ([]byte, error) { return []byte(k.String()), nil }

// Error names the action that failed so the engine can report it without knowing which scorer ran.
type Error struct {
	Action string
	Kind   Kind
	Err    error
	// KeyRejected is set when the asker refused its API key. No on_error value hides it: it fails the whole check.
	KeyRejected bool
}

func (e *Error) Error() string { return e.Err.Error() }
func (e *Error) Unwrap() error { return e.Err }

type Node struct {
	Name         string
	Scorer       Scorer
	Min          Threshold
	MaxKeep      int
	FailOnError  bool
	ListRejected bool
	// Under on_error: skip, the node passes its candidates on instead of the file being skipped.
	PassThroughOnSkip bool
	// Dropping every candidate means the node found nothing worth judging, not that none were relevant.
	Screens bool
	// MinName is a score node's lowest kept level, which --debug names in place of a threshold.
	MinName string
}

// Skipped is a node error the node recovered from by passing its candidates on unchanged.
type Skipped struct{ Err error }

func (e *Skipped) Error() string { return e.Err.Error() }
func (e *Skipped) Unwrap() error { return e.Err }

// decision is what a node did with one file's candidates, kept as data so the debug report is a separate step.
type decision struct {
	received   int
	kept       []Candidate
	passed     []Candidate
	below      []Candidate
	qualifying []Candidate
	floor      Threshold
}

func (n Node) Apply(ctx context.Context, file File, debug Debug, candidates []Candidate) ([]Candidate, error) {
	decided, err := n.decide(ctx, file, debug, candidates)
	if err != nil {
		if n.FailOnError || !n.PassThroughOnSkip || ctx.Err() != nil || KeyRejected(err) {
			return nil, err
		}

		return candidates, &Skipped{Err: err}
	}

	if debug.DebugEnabled() {
		n.report(debug, decided)
	}

	return slices.Concat(decided.kept, decided.passed), nil
}

// KeyRejected reports whether err is an asker's refusal of its API key.
func KeyRejected(err error) bool {
	nodeErr, ok := errors.AsType[*Error](err)
	return ok && nodeErr.KeyRejected
}

func (n Node) decide(ctx context.Context, file File, debug Debug, candidates []Candidate) (decision, error) {
	if len(candidates) == 0 {
		return decision{}, nil
	}

	scores, err := n.Scorer.Score(ctx, file, debug, candidates)
	if err != nil {
		var nodeErr *Error
		if errors.As(err, &nodeErr) {
			return decision{}, err
		}

		return decision{}, &Error{Action: "scoring candidates", Err: err}
	}

	if len(scores) != len(candidates) {
		return decision{}, &Error{
			Action: "scoring candidates",
			Err: fmt.Errorf(
				"scorer returned %d scores for %d candidates",
				len(scores),
				len(candidates),
			),
		}
	}

	floor := n.Min
	if floor == nil {
		floor = FixedMin(0)
	}

	decided := partition(candidates, scores, floor)
	decided.kept = decided.qualifying

	if n.MaxKeep > 0 && len(decided.kept) > n.MaxKeep {
		decided.kept = decided.kept[:n.MaxKeep]
	}

	return decided, nil
}

func partition(candidates []Candidate, scores []float64, floor Threshold) decision {
	decided := decision{received: len(candidates), floor: floor}
	for i, candidate := range candidates {
		if math.IsInf(scores[i], 1) {
			decided.passed = append(decided.passed, candidate)
			continue
		}

		candidate.Score = scores[i]
		if candidate.Score >= floor.For(candidate.ADR) {
			decided.qualifying = append(decided.qualifying, candidate)
		} else {
			decided.below = append(decided.below, candidate)
		}
	}

	sort.SliceStable(decided.qualifying, func(i, j int) bool { return decided.qualifying[i].Score > decided.qualifying[j].Score })
	sort.SliceStable(decided.below, func(i, j int) bool { return decided.below[i].Score > decided.below[j].Score })

	return decided
}

func (d decision) cut() []Candidate { return d.qualifying[len(d.kept):] }

func (n Node) report(debug Debug, decided decision) {
	debug.Debug("Node %s: %d candidate(s) received, %d kept", n.Name, decided.received, len(decided.kept)+len(decided.passed))
	for _, candidate := range decided.kept {
		debug.Debug("Kept: %s (score %.2f)", candidate.ADR.Title, candidate.Score)
	}

	for _, candidate := range decided.passed {
		debug.Debug("Kept: %s (not scored by this node)", candidate.ADR.Title)
	}

	if n.ListRejected {
		n.reportEachRejected(debug, decided)
		return
	}

	if len(decided.below) > 0 {
		thresholds := make([]float64, len(decided.below))
		for i, candidate := range decided.below {
			thresholds[i] = decided.floor.For(candidate.ADR)
		}

		debug.Debug("Below threshold: %d ADR(s), %s (%s)", len(decided.below), spread("score", scoresOf(decided.below)), n.floorText(thresholds))
	}

	if cut := decided.cut(); len(cut) > 0 {
		debug.Debug("Cut by top-K limit: %d ADR(s), %s (limit %d)", len(cut), spread("score", scoresOf(cut)), n.MaxKeep)
	}
}

func (n Node) reportEachRejected(debug Debug, decided decision) {
	for _, candidate := range decided.below {
		debug.Debug(
			"Below threshold: %s (score %.2f < %s)",
			candidate.ADR.Title,
			candidate.Score,
			n.floorText([]float64{decided.floor.For(candidate.ADR)}),
		)
	}

	for i, candidate := range decided.cut() {
		debug.Debug(
			"Cut by top-K limit: %s (score %.2f, rank %d of %d qualifying ADRs)",
			candidate.ADR.Title,
			candidate.Score,
			len(decided.kept)+i+1,
			len(decided.qualifying),
		)
	}
}

// floorText prints "threshold 0.30", or "min loosely, from 0.50" for a score node.
func (n Node) floorText(floors []float64) string {
	if n.MinName != "" {
		return fmt.Sprintf("min %s, from %.2f", n.MinName, slices.Min(floors))
	}

	return spread("threshold", floors)
}

func scoresOf(candidates []Candidate) []float64 {
	scores := make([]float64, len(candidates))
	for i, candidate := range candidates {
		scores[i] = candidate.Score
	}

	return scores
}

// spread prints "score 0.71" when the values round alike, else "scores 0.31 to 0.59".
func spread(noun string, values []float64) string {
	low := fmt.Sprintf("%.2f", slices.Min(values))
	high := fmt.Sprintf("%.2f", slices.Max(values))

	if low == high {
		return noun + " " + low
	}

	return fmt.Sprintf("%ss %s to %s", noun, low, high)
}
