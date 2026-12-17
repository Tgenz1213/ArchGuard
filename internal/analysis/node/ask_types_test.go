package node_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/tgenz1213/archguard/internal/analysis/node"
	"github.com/tgenz1213/archguard/internal/inference"
	"github.com/tgenz1213/archguard/internal/output"
)

var (
	choice = node.Question{
		Type:    inference.QuestionChoice,
		Options: map[string]string{"breaks": "breaks it", "risks": "may break it", "follows": "follows it"},
		Keep:    []string{"breaks", "risks"},
	}
	score = node.Question{
		Type:   inference.QuestionScore,
		Levels: []inference.Level{{Name: "none", Description: "unrelated"}, {Name: "loosely", Description: "touches it"}, {Name: "directly", Description: "governs it"}},
	}
)

// typedAsker answers each question from the answer listed for the ADR content its instructions end with, on the given side.
type typedAsker struct {
	answers map[string]map[string]inference.Answer
	asked   []map[string]inference.Question
}

func (a *typedAsker) Ask(_ context.Context, state string, questions map[string]inference.Question) (inference.AskReply, error) {
	a.asked = append(a.asked, questions)

	answers := make(map[string]inference.Answer, len(questions))
	for name, question := range questions {
		for content, answer := range a.answers[state] {
			if strings.HasSuffix(question.Instructions, content) {
				answers[name] = answer
			}
		}
	}

	return inference.AskReply{Answers: answers}, nil
}

func choiceAnswer(breaks, risks, follows float64) inference.Answer {
	return inference.Answer{Probabilities: map[string]float64{"breaks": breaks, "risks": risks, "follows": follows}}
}

func TestADRAsk_ChoiceAddsUpTheKeptOptions(t *testing.T) {
	asker := &typedAsker{answers: map[string]map[string]inference.Answer{"code": {
		"ADR-A": choiceAnswer(0.3, 0.4, 0.3),
		"ADR-B": choiceAnswer(0.1, 0.1, 0.8),
		"ADR-C": choiceAnswer(0.9, 0.05, 0.05),
	}}}
	n := node.NewADRAskNode(asker, "Which applies? {adr}", choice, 0.5, 0)

	kept, err := n.Apply(t.Context(), fakeFile{text: "code"}, node.NoDebug, []node.Candidate{contentCandidate("a", "ADR-A"), contentCandidate("b", "ADR-B"), contentCandidate("c", "ADR-C")})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}

	if ids(kept) != "c,a" || kept[1].Score < 0.69 || kept[1].Score > 0.71 {
		t.Errorf("kept %s (%v), want c then a, with a scoring breaks + risks = 0.7", ids(kept), kept)
	}

	question := asker.asked[0]["adr0"]
	if question.Type != inference.QuestionChoice || len(question.Options) != 3 || question.Instructions != "Which applies? ADR-A" {
		t.Errorf("asked %+v, want the choice question with its options and the ADR filled in", question)
	}
}

func TestADRAsk_ChoiceKeepsATotalThatMeetsTheThresholdExactly(t *testing.T) {
	asker := &typedAsker{answers: map[string]map[string]inference.Answer{"code": {"ADR-A": choiceAnswer(0.7, 0.1, 0.2)}}}
	n := node.NewADRAskNode(asker, "Which applies? {adr}", choice, 0.8, 0)

	kept, err := n.Apply(t.Context(), fakeFile{text: "code"}, node.NoDebug, []node.Candidate{contentCandidate("a", "ADR-A")})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}

	if ids(kept) != "a" {
		t.Errorf("kept %q, want a: 0.7 + 0.1 meets a threshold of 0.8", ids(kept))
	}
}

func TestADRAsk_ScoreKeepsFromTheNearestLevelBestFirst(t *testing.T) {
	asker := &typedAsker{answers: map[string]map[string]inference.Answer{"code": {
		"ADR-A": {Score: 1.5},
		"ADR-B": {Score: 1.49},
		"ADR-C": {Score: 1.9},
		"ADR-D": {Score: 1.6},
	}}}
	n := node.NewADRAskNode(asker, "How much? {adr}", score, 1.5, 2)

	kept, err := n.Apply(t.Context(), fakeFile{text: "code"}, node.NoDebug, []node.Candidate{contentCandidate("a", "ADR-A"), contentCandidate("b", "ADR-B"), contentCandidate("c", "ADR-C"), contentCandidate("d", "ADR-D")})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}

	if ids(kept) != "c,d" {
		t.Errorf("kept %s, want the two best of those scoring 1.5 or more", ids(kept))
	}

	if levels := asker.asked[0]["adr0"].Levels; len(levels) != 3 || levels[2].Name != "directly" {
		t.Errorf("asked levels %+v, want the three levels in order", levels)
	}
}

func TestRuleAsk_ScoreTakesTheHighestRule(t *testing.T) {
	asker := &typedAsker{answers: map[string]map[string]inference.Answer{"code": {"no prints": {Score: 0.4}, "no globals": {Score: 1.7}}}}

	scores, err := (&node.RuleAsk{Asker: asker, Instructions: "How much? {rule}", Question: score}).Score(t.Context(), fakeFile{text: "code"}, node.NoDebug, []node.Candidate{ruledCandidate("a", "no prints", "no globals")})
	if err != nil {
		t.Fatalf("Score: %v", err)
	}

	if scores[0] != 1.7 {
		t.Errorf("score = %v, want the highest rule's 1.7", scores[0])
	}
}

func TestADRAsk_ChoiceTakesTheHigherSidesTotalNotEachOptionsHigher(t *testing.T) {
	asker := &typedAsker{answers: map[string]map[string]inference.Answer{
		"before": {"ADR-A": choiceAnswer(0.4, 0.0, 0.6)},
		"after":  {"ADR-A": choiceAnswer(0.0, 0.3, 0.7)},
	}}

	scores, err := (&node.ADRAsk{Asker: asker, Instructions: "Which? {adr}", Question: choice}).Score(t.Context(), sidedFile{sides: []string{"before", "after"}}, node.NoDebug, []node.Candidate{contentCandidate("a", "ADR-A")})
	if err != nil {
		t.Fatalf("Score: %v", err)
	}

	if scores[0] != 0.4 {
		t.Errorf("score = %v, want the before side's 0.4, not 0.4 + 0.3 from two answers", scores[0])
	}
}

func TestADRAsk_ScoreTakesTheHigherSide(t *testing.T) {
	asker := &typedAsker{answers: map[string]map[string]inference.Answer{
		"before": {"ADR-A": {Score: 1.8}},
		"after":  {"ADR-A": {Score: 0.2}},
	}}

	scores, err := (&node.ADRAsk{Asker: asker, Instructions: "How much? {adr}", Question: score}).Score(t.Context(), sidedFile{sides: []string{"before", "after"}}, node.NoDebug, []node.Candidate{contentCandidate("a", "ADR-A")})
	if err != nil {
		t.Fatalf("Score: %v", err)
	}

	if scores[0] != 1.8 {
		t.Errorf("score = %v, want the before side's 1.8", scores[0])
	}
}

func scoreNodeDebug(t *testing.T, listRejected bool) string {
	t.Helper()

	asker := &typedAsker{answers: map[string]map[string]inference.Answer{"code": {"ADR-A": {Score: 0.4}, "ADR-B": {Score: 0.2}}}}
	n := node.NewADRAskNode(asker, "How much? {adr}", score, 0.5, 0)
	n.MinName = "loosely"
	n.ListRejected = listRejected

	var buf bytes.Buffer
	if _, err := n.Apply(t.Context(), fakeFile{text: "code"}, output.New(&buf, true), []node.Candidate{contentCandidate("a", "ADR-A"), contentCandidate("b", "ADR-B")}); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	return buf.String()
}

func TestNode_DebugNamesAScoreNodesFloorByItsLevel(t *testing.T) {
	if got := scoreNodeDebug(t, false); !strings.Contains(got, "Below threshold: 2 ADR(s), scores 0.20 to 0.40 (min loosely, from 0.50)") {
		t.Errorf("debug output doesn't name the floor by its level:\n%s", got)
	}
}

func TestNode_DebugRejectedNamesAScoreNodesFloorByItsLevel(t *testing.T) {
	if got := scoreNodeDebug(t, true); !strings.Contains(got, "Below threshold: ADR a (score 0.40 < min loosely, from 0.50)") {
		t.Errorf("debug output doesn't name the floor by its level:\n%s", got)
	}
}
