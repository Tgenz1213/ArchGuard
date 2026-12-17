package node_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/tgenz1213/archguard/internal/analysis/node"
	"github.com/tgenz1213/archguard/internal/index"
	"github.com/tgenz1213/archguard/internal/inference"
	"github.com/tgenz1213/archguard/internal/output"
)

type fakeAsker struct {
	answer func(instructions string) float64
	err    error
	calls  []map[string]string
	states []string
}

func (f *fakeAsker) Ask(_ context.Context, state string, asked map[string]inference.Question) (inference.AskReply, error) {
	questions := instructionsOf(asked)
	f.calls = append(f.calls, questions)
	f.states = append(f.states, state)

	if f.err != nil {
		return inference.AskReply{}, f.err
	}

	answers := make(map[string]float64, len(questions))
	for name, instructions := range questions {
		answers[name] = f.answer(instructions)
	}

	return inference.AskReply{Answers: yesAnswers(answers)}, nil
}

func instructionsOf(questions map[string]inference.Question) map[string]string {
	texts := make(map[string]string, len(questions))
	for name, question := range questions {
		texts[name] = question.Instructions
	}

	return texts
}

func yesAnswers(probabilities map[string]float64) map[string]inference.Answer {
	if probabilities == nil {
		return nil
	}

	answers := make(map[string]inference.Answer, len(probabilities))
	for name, yes := range probabilities {
		answers[name] = inference.Answer{Yes: yes}
	}

	return answers
}

// Answers 0.9 to a question naming any of the given rule statements, 0.1 to the rest.
func breaks(statements ...string) func(string) float64 {
	return func(instructions string) float64 {
		for _, statement := range statements {
			if strings.Contains(instructions, statement) {
				return 0.9
			}
		}

		return 0.1
	}
}

func ruledCandidate(id string, statements ...string) node.Candidate {
	rules := make(index.Rules, len(statements))
	for i, statement := range statements {
		rules[i] = index.Rule{Statement: statement}
	}

	return node.Candidate{ADR: &index.ADR{ID: id, Title: "ADR " + id, Rules: rules}, Score: 0.7}
}

func TestAskNode_KeepsADRsWithABrokenRuleInOneCall(t *testing.T) {
	asker := &fakeAsker{answer: breaks("no prints")}
	s := node.NewAskNode(asker, "", node.Question{}, 0.3, 0)
	candidates := []node.Candidate{
		ruledCandidate("a", "no globals", "no prints"),
		ruledCandidate("b", "no globals"),
		ruledCandidate("c"),
	}

	got, err := s.Apply(t.Context(), fakeFile{text: "+fmt.Println(x)"}, node.NoDebug, candidates)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}

	if ids(got) != "a,c" {
		t.Errorf("kept %s, want a (a rule scored 0.9) and c (no rules, passed through)", ids(got))
	}

	if len(asker.calls) != 1 || len(asker.calls[0]) != 3 {
		t.Fatalf("calls = %v, want one call with a question per rule of a and b", asker.calls)
	}

	if asker.states[0] != "+fmt.Println(x)" {
		t.Errorf("state = %q, want the judged text with its diff markers", asker.states[0])
	}

	if got[0].Score != 0.9 || got[1].Score != 0.7 {
		t.Errorf("scores = %v, %v; want a's best rule score and c's earlier score", got[0].Score, got[1].Score)
	}
}

func TestAskNode_MakesNoCallWithoutQuestionsOrContent(t *testing.T) {
	tests := []struct {
		name       string
		candidates []node.Candidate
		text       string
	}{
		{"no candidate has rules", []node.Candidate{ruledCandidate("a"), ruledCandidate("b")}, "code"},
		{"empty content", []node.Candidate{ruledCandidate("a", "no prints")}, "  \n"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			asker := &fakeAsker{answer: breaks()}

			got, err := node.NewAskNode(asker, "", node.Question{}, 0.3, 0).Apply(t.Context(), fakeFile{text: tt.text}, node.NoDebug, tt.candidates)
			if err != nil {
				t.Fatalf("Apply: %v", err)
			}

			if len(got) != len(tt.candidates) || len(asker.calls) != 0 {
				t.Errorf("kept %s after %d call(s), want every candidate and no call", ids(got), len(asker.calls))
			}
		})
	}
}

func TestAskNode_QuestionCarriesTheRuleAndItsExamples(t *testing.T) {
	asker := &fakeAsker{answer: breaks()}
	candidate := node.Candidate{ADR: &index.ADR{ID: "a", Rules: index.Rules{{
		Statement: "Code MUST NOT print to stdout.",
		Violating: []string{"fmt.Println(x)"},
		Compliant: []string{"log.Info(x)"},
	}}}}

	if _, err := node.NewAskNode(asker, "", node.Question{}, 0.3, 0).Apply(t.Context(), fakeFile{text: "code"}, node.NoDebug, []node.Candidate{candidate}); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	for _, question := range asker.calls[0] {
		for _, want := range []string{"Code MUST NOT print to stdout.", "fmt.Println(x)", "log.Info(x)"} {
			if !strings.Contains(question, want) {
				t.Errorf("question %q lacks %q", question, want)
			}
		}
	}
}

func TestAskNode_Errors(t *testing.T) {
	tooLarge := fmt.Errorf("asking: %w", inference.ErrInputTooLarge)
	unauthorized := fmt.Errorf("asking: %w", inference.ErrKeyRejected)
	outage := errors.New("connection refused")

	tests := []struct {
		name     string
		err      error
		failOn   bool
		wantKind node.Kind
		skipped  bool
	}{
		{"skip passes candidates through", outage, false, node.KindUnavailable, true},
		{"skip does not hide a rejected key", unauthorized, false, node.KindUnavailable, false},
		{"fail reports a rejected key", unauthorized, true, node.KindUnavailable, false},
		{"fail reports an unavailable dependency", outage, true, node.KindUnavailable, false},
		{"fail reports input over the size limit as a precondition", tooLarge, true, node.KindPreconditionNotMet, false},
		{"skip passes input over the size limit through as a precondition", tooLarge, false, node.KindPreconditionNotMet, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := node.NewAskNode(&fakeAsker{err: tt.err}, "", node.Question{}, 0.3, 0)
			s.FailOnError = tt.failOn
			candidates := []node.Candidate{ruledCandidate("a", "no prints"), ruledCandidate("b", "no globals")}

			got, err := s.Apply(t.Context(), fakeFile{text: "code"}, node.NoDebug, candidates)

			var skipped *node.Skipped
			if errors.As(err, &skipped) != tt.skipped {
				t.Fatalf("err = %v, want skipped %v", err, tt.skipped)
			}

			if tt.skipped && ids(got) != "a,b" {
				t.Errorf("kept %s, want every candidate unchanged", ids(got))
			}

			if want := errors.Is(tt.err, inference.ErrKeyRejected); node.KeyRejected(err) != want {
				t.Errorf("KeyRejected(%v) = %v, want %v", err, !want, want)
			}

			var nodeErr *node.Error
			if !errors.As(err, &nodeErr) || nodeErr.Kind != tt.wantKind {
				t.Errorf("err = %v, want a node error of kind %v", err, tt.wantKind)
			}
		})
	}
}

func TestAskNode_InputTooLargeKeepsTheCauseOutOfTheMessage(t *testing.T) {
	const rawBody = `{"detail":{"error_type":"max_tokens_exceeded"}}`

	cause := fmt.Errorf("jev api error: 400 Bad Request: %s: %w", rawBody, inference.ErrInputTooLarge)
	s := node.NewAskNode(&fakeAsker{err: cause}, "", node.Question{}, 0.3, 0)
	s.FailOnError = true

	_, err := s.Apply(t.Context(), fakeFile{text: "code"}, node.NoDebug, []node.Candidate{ruledCandidate("a", "no prints")})

	if !errors.Is(err, cause) || !errors.Is(err, inference.ErrInputTooLarge) {
		t.Fatalf("err = %v, want it to wrap the asker's error", err)
	}

	if strings.Contains(err.Error(), rawBody) {
		t.Errorf("err = %q, want the asker's raw body left out of the message", err)
	}
}

func TestAskNode_MissingAnswerIsAnError(t *testing.T) {
	asker := askerFunc(func(map[string]string) map[string]float64 { return map[string]float64{} })
	s := node.NewAskNode(asker, "", node.Question{}, 0.3, 0)
	s.FailOnError = true

	if _, err := s.Apply(t.Context(), fakeFile{text: "code"}, node.NoDebug, []node.Candidate{ruledCandidate("a", "no prints")}); err == nil {
		t.Fatal("expected an error when a question gets no answer")
	}
}

type askerFunc func(questions map[string]string) map[string]float64

func (f askerFunc) Ask(_ context.Context, _ string, questions map[string]inference.Question) (inference.AskReply, error) {
	return inference.AskReply{Answers: yesAnswers(f(instructionsOf(questions)))}, nil
}

func TestAskNode_TopKLeavesPassedThroughCandidates(t *testing.T) {
	s := node.NewAskNode(&fakeAsker{answer: breaks("no prints", "no globals")}, "", node.Question{}, 0.3, 1)
	var buf bytes.Buffer
	candidates := []node.Candidate{ruledCandidate("a", "no prints"), ruledCandidate("b", "no globals"), ruledCandidate("c")}

	got, err := s.Apply(t.Context(), fakeFile{text: "code"}, output.New(&buf, true), candidates)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}

	if ids(got) != "a,c" {
		t.Errorf("kept %s, want the top screened ADR and the one without rules", ids(got))
	}

	if !strings.Contains(buf.String(), "Kept: ADR c (not scored by this node)") {
		t.Errorf("debug output does not show c passing through:\n%s", buf.String())
	}
}

type sidedFile struct{ sides []string }

func (sidedFile) Path() string                     { return "a.go" }
func (sidedFile) QueryText(context.Context) string { return "" }
func (f sidedFile) Sides() []string                { return f.sides }

func TestRuleAsk_ScoresEachCandidateByItsHigherSide(t *testing.T) {
	asker := sideAsker(func(state string, questions map[string]string) (map[string]float64, error) {
		answers := make(map[string]float64, len(questions))
		for name := range questions {
			answers[name] = map[string]float64{"before": 0.8, "after": 0.2}[state]
		}

		return answers, nil
	})

	scores, err := (&node.RuleAsk{Asker: asker}).Score(t.Context(), sidedFile{sides: []string{"before", " ", "after"}}, node.NoDebug, []node.Candidate{ruledCandidate("a", "no globals")})
	if err != nil {
		t.Fatalf("Score: %v", err)
	}

	if len(scores) != 1 || scores[0] != 0.8 {
		t.Errorf("scores = %v, want [0.8], the before side's answer", scores)
	}
}

func TestRuleAsk_StopsBetweenSidesWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	calls := 0
	asker := sideAsker(func(_ string, questions map[string]string) (map[string]float64, error) {
		calls++
		cancel()

		answers := make(map[string]float64, len(questions))
		for name := range questions {
			answers[name] = 0.1
		}

		return answers, nil
	})

	_, err := (&node.RuleAsk{Asker: asker}).Score(ctx, sidedFile{sides: []string{"before", "after"}}, node.NoDebug, []node.Candidate{ruledCandidate("a", "no globals")})
	if !errors.Is(err, context.Canceled) || calls != 1 {
		t.Errorf("err = %v after %d call(s), want context.Canceled after 1", err, calls)
	}
}

type sideAsker func(state string, questions map[string]string) (map[string]float64, error)

func (f sideAsker) Ask(_ context.Context, state string, questions map[string]inference.Question) (inference.AskReply, error) {
	answers, err := f(state, instructionsOf(questions))

	return inference.AskReply{Answers: yesAnswers(answers)}, err
}

func TestRuleAsk_ASideMissingAnAnswerFails(t *testing.T) {
	asker := sideAsker(func(state string, questions map[string]string) (map[string]float64, error) {
		if state == "after" {
			return map[string]float64{}, nil
		}

		answers := make(map[string]float64, len(questions))
		for name := range questions {
			answers[name] = 0.1
		}

		return answers, nil
	})

	_, err := (&node.RuleAsk{Asker: asker}).Score(t.Context(), sidedFile{sides: []string{"before", "after"}}, node.NoDebug, []node.Candidate{ruledCandidate("a", "no globals")})
	if err == nil || !strings.Contains(err.Error(), "no answer") {
		t.Errorf("err = %v, want a missing-answer error for the after side", err)
	}
}
