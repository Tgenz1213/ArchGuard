package node

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/tgenz1213/archguard/internal/config"
	"github.com/tgenz1213/archguard/internal/index"
	"github.com/tgenz1213/archguard/internal/inference"
)

const askAction = "asking about candidates"

type inputTooLargeError struct {
	err error
	// What else was sent beside the file, since the model's error doesn't say which was too large.
	alongside string
}

func (e *inputTooLargeError) Error() string {
	return "the file or its " + e.alongside + " are over the model's input limit"
}

func (e *inputTooLargeError) Unwrap() error { return e.err }

// Question is what an ask node asks beside its instructions, and how an answer becomes a score. Its zero value asks yes/no.
type Question struct {
	Type    string
	Options map[string]string
	Levels  []inference.Level
	// The choice options whose probabilities add up to the score.
	Keep []string
}

func (q Question) asked(instructions string) inference.Question {
	kind := q.Type
	if kind == "" {
		kind = inference.QuestionNoul
	}

	return inference.Question{Type: kind, Instructions: instructions, Options: q.Options, Levels: q.Levels}
}

// Adding up probabilities can land a rounding error below a threshold they meet, as 0.7 + 0.1 does below 0.8.
const choicePrecision = 1e9

// value scores one answer: the probability of yes, the kept options' probabilities added up, or the score itself.
func (q Question) value(answer inference.Answer) float64 {
	switch q.Type {
	case inference.QuestionChoice:
		total := 0.0
		for _, option := range q.Keep {
			total += answer.Probabilities[option]
		}

		return math.Round(total*choicePrecision) / choicePrecision
	case inference.QuestionScore:
		return answer.Score
	default:
		return answer.Yes
	}
}

// RuleAsk scores a candidate by its likeliest-broken rule; a candidate with no rules passes through.
type RuleAsk struct {
	Asker inference.Asker
	// Asked once per rule with {rule} replaced; empty asks the breaks-a-rule preset's question.
	Instructions string
	Question     Question
}

func (r *RuleAsk) Score(ctx context.Context, file File, _ Debug, candidates []Candidate) ([]float64, error) {
	scores := unscoredByThisNode(len(candidates))

	asked, owner := ruleQuestions(r.instructions(), r.Question, candidates)
	if len(asked) == 0 {
		return scores, nil
	}

	sides := nonBlankSides(file)
	if len(sides) == 0 {
		return scores, nil
	}

	answers, err := r.Question.askEachSide(ctx, r.Asker, sides, asked, "rules")
	if err != nil {
		return nil, err
	}

	for name, candidate := range owner {
		value := answers[name]
		if math.IsInf(scores[candidate], 1) || value > scores[candidate] {
			scores[candidate] = value
		}
	}

	return scores, nil
}

func nonBlankSides(file File) []string {
	return slices.DeleteFunc(slices.Clone(file.Sides()), func(side string) bool { return strings.TrimSpace(side) == "" })
}

// askEachSide asks every question about each side and keeps each question's higher value, so what a change removes still counts.
// Each side's answer becomes a value before the two are compared, so a choice never adds up options from different answers.
// Every side must answer every question; one side never fills in for the other.
func (q Question) askEachSide(ctx context.Context, asker inference.Asker, sides []string, questions map[string]inference.Question, alongside string) (map[string]float64, error) {
	highest := make(map[string]float64, len(questions))

	for _, side := range sides {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		reply, err := asker.Ask(ctx, side, questions)
		if err != nil {
			return nil, askError(err, alongside)
		}

		for name := range questions {
			answer, ok := reply.Answers[name]
			if !ok {
				return nil, &Error{Action: askAction, Err: fmt.Errorf("no answer for question %s", name)}
			}

			value := q.value(answer)
			if previous, seen := highest[name]; !seen || value > previous {
				highest[name] = value
			}
		}
	}

	return highest, nil
}

func (r *RuleAsk) instructions() string {
	if r.Instructions == "" {
		return config.BreaksARuleInstructions
	}

	return r.Instructions
}

// ruleQuestions returns each question and the index of the candidate it asks about, both by question name.
func ruleQuestions(instructions string, question Question, candidates []Candidate) (map[string]inference.Question, map[string]int) {
	asked := make(map[string]inference.Question)
	owner := make(map[string]int)

	for i, candidate := range candidates {
		for j, rule := range candidate.ADR.Rules {
			name := fmt.Sprintf("adr%d_rule%d", i, j)
			asked[name] = question.asked(strings.ReplaceAll(instructions, "{rule}", ruleText(rule)))
			owner[name] = i
		}
	}

	return asked, owner
}

func unscoredByThisNode(n int) []float64 {
	scores := make([]float64, n)
	for i := range scores {
		scores[i] = math.Inf(1)
	}

	return scores
}

func ruleText(rule index.Rule) string {
	var text strings.Builder

	text.WriteString(rule.Statement)

	if len(rule.Violating) > 0 {
		text.WriteString("\nCode like this breaks it:\n" + strings.Join(rule.Violating, "\n"))
	}

	if len(rule.Compliant) > 0 {
		text.WriteString("\nCode like this follows it:\n" + strings.Join(rule.Compliant, "\n"))
	}

	return text.String()
}

func askError(err error, alongside string) error {
	if errors.Is(err, inference.ErrInputTooLarge) {
		return &Error{Action: askAction, Kind: KindPreconditionNotMet, Err: &inputTooLargeError{err: err, alongside: alongside}}
	}

	if errors.Is(err, inference.ErrKeyRejected) {
		return &Error{Action: askAction, Err: err, KeyRejected: true}
	}

	return &Error{Action: askAction, Err: err}
}

func NewAskNode(asker inference.Asker, instructions string, question Question, threshold float64, topK int) Node {
	return Node{
		Name:              "ask",
		Scorer:            &RuleAsk{Asker: asker, Instructions: instructions, Question: question},
		Min:               FixedMin(threshold),
		MaxKeep:           topK,
		PassThroughOnSkip: true,
		Screens:           true,
	}
}
