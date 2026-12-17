package config

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

const screenNode = "\n    - name: screen\n      job: ask\n      with: system-one\n      for_each: rule\n      instructions: \"{rule}\"\n"

const choiceCriteria = "      criteria:\n        breaks: the code breaks the rule\n        follows: the code follows the rule\n        unrelated: the rule doesn't apply\n"

const scoreCriteria = "      criteria:\n        - none: the rule doesn't apply\n        - loosely: the code touches the rule\n        - directly: the rule governs this code\n"

func choiceNode(keep string) string {
	return pipelineWith(screenNode + "      type: choice\n" + choiceCriteria + keep)
}

func scoreNode(keep string) string {
	return pipelineWith(screenNode + "      type: score\n" + scoreCriteria + keep)
}

func TestParsePipeline_ChoiceQuestion(t *testing.T) {
	nodes, err := parseFromYAML(t, "", choiceNode("      keep:\n        options: [breaks, unrelated]\n        threshold: 0.6\n        top_k: 2\n"))
	if err != nil {
		t.Fatal(err)
	}

	got := nodes[1]

	wantOptions := map[string]string{"breaks": "the code breaks the rule", "follows": "the code follows the rule", "unrelated": "the rule doesn't apply"}
	if got.Question.Type != QuestionChoice || !reflect.DeepEqual(got.Question.Options, wantOptions) || got.Question.Levels != nil {
		t.Errorf("question = %+v, want the three options", got.Question)
	}

	if !reflect.DeepEqual(got.KeepOptions, []string{"breaks", "unrelated"}) || got.Threshold != 0.6 || got.TopK != 2 || got.KeepMin != "" {
		t.Errorf("keep = options %v, threshold %v, top_k %d, min %q", got.KeepOptions, got.Threshold, got.TopK, got.KeepMin)
	}
}

func TestParsePipeline_ScoreQuestion(t *testing.T) {
	nodes, err := parseFromYAML(t, "", scoreNode("      keep:\n        min: directly\n        top_k: 1\n"))
	if err != nil {
		t.Fatal(err)
	}

	got := nodes[1]

	wantLevels := []Level{{"none", "the rule doesn't apply"}, {"loosely", "the code touches the rule"}, {"directly", "the rule governs this code"}}
	if got.Question.Type != QuestionScore || !reflect.DeepEqual(got.Question.Levels, wantLevels) || got.Question.Options != nil {
		t.Errorf("question = %+v, want the three levels in order", got.Question)
	}

	if got.KeepMin != "directly" || got.Threshold != 1.5 || got.TopK != 1 || got.KeepOptions != nil {
		t.Errorf("keep = min %q, threshold %v, top_k %d, options %v; want the nearest-level floor 1.5", got.KeepMin, got.Threshold, got.TopK, got.KeepOptions)
	}
}

func TestParsePipeline_CriteriaLimits(t *testing.T) {
	options := func(n int) string {
		var b strings.Builder
		b.WriteString("      criteria:\n")
		for i := range n {
			fmt.Fprintf(&b, "        o%d: option %d\n", i, i)
		}

		return b.String()
	}
	levels := func(n int) string {
		var b strings.Builder
		b.WriteString("      criteria:\n")
		for i := range n {
			fmt.Fprintf(&b, "        - l%d: level %d\n", i, i)
		}

		return b.String()
	}

	tests := []struct {
		name  string
		yaml  string
		valid bool
	}{
		{"1 option", screenNode + "      type: choice\n" + options(1) + "      keep:\n        options: [o0]\n        threshold: 0.5\n", false},
		{"2 options", screenNode + "      type: choice\n" + options(2) + "      keep:\n        options: [o0]\n        threshold: 0.5\n", true},
		{"255 options", screenNode + "      type: choice\n" + options(255) + "      keep:\n        options: [o0]\n        threshold: 0.5\n", true},
		{"256 options", screenNode + "      type: choice\n" + options(256) + "      keep:\n        options: [o0]\n        threshold: 0.5\n", false},
		{"1 level", screenNode + "      type: score\n" + levels(1) + "      keep:\n        min: l0\n", false},
		{"2 levels", screenNode + "      type: score\n" + levels(2) + "      keep:\n        min: l1\n", true},
		{"10 levels", screenNode + "      type: score\n" + levels(10) + "      keep:\n        min: l9\n", true},
		{"11 levels", screenNode + "      type: score\n" + levels(11) + "      keep:\n        min: l1\n", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseFromYAML(t, "", pipelineWith(tt.yaml))
			if tt.valid && err != nil {
				t.Errorf("unexpected error: %v", err)
			}

			if !tt.valid && (err == nil || !strings.Contains(err.Error(), "must have")) {
				t.Errorf("err = %v, want one naming the limits", err)
			}
		})
	}
}

func TestParsePipeline_InvalidCriteriaAndKeep(t *testing.T) {
	choice := screenNode + "      type: choice\n"
	score := screenNode + "      type: score\n"

	tests := []struct {
		name string
		yaml string
		want []string
	}{
		{"choice without criteria", choice + "      keep:\n        options: [a]\n        threshold: 0.5\n", []string{`node "screen"`, "criteria is required for type: choice"}},
		{"score without criteria", score + "      keep:\n        min: a\n", []string{`node "screen"`, "criteria is required for type: score"}},
		{"criteria on noul", screenNode + "      type: noul\n" + choiceCriteria + "      keep:\n        threshold: 0.3\n", []string{`node "screen"`, "criteria isn't allowed for type: noul"}},
		{"choice criteria as a list", choice + scoreCriteria + "      keep:\n        options: [none]\n        threshold: 0.5\n", []string{`node "screen".criteria`, "mapping of option names"}},
		{"score criteria as a mapping", score + choiceCriteria + "      keep:\n        min: follows\n", []string{`node "screen".criteria`, "list of levels"}},
		{"level of two pairs", score + "      criteria:\n        - none: a\n          low: b\n        - high: c\n      keep:\n        min: high\n", []string{`node "screen".criteria[0]`, "one name: description pair"}},
		{"level as plain text", score + "      criteria:\n        - none\n        - high: c\n      keep:\n        min: high\n", []string{`node "screen".criteria[0]`, "one name: description pair"}},
		{"repeated level", score + "      criteria:\n        - low: a\n        - low: b\n      keep:\n        min: low\n", []string{`node "screen".criteria`, `"low" is listed twice`}},
		{"repeated option", choice + "      criteria:\n        a: one\n        a: two\n      keep:\n        options: [a]\n        threshold: 0.5\n", []string{`node "screen".criteria`, `"a" is listed twice`}},
		{"non-text option name", choice + "      criteria:\n        true: yes\n        b: no\n      keep:\n        options: [b]\n        threshold: 0.5\n", []string{`node "screen".criteria`, `"true"`, "written as text"}},
		{"numeric level name", score + "      criteria:\n        - 1: low\n        - high: c\n      keep:\n        min: high\n", []string{`node "screen".criteria`, `"1"`, "written as text"}},
		{"empty description", choice + "      criteria:\n        a: \"\"\n        b: no\n      keep:\n        options: [b]\n        threshold: 0.5\n", []string{`node "screen".criteria.a`, "non-empty string"}},
		{"placeholder in criteria", choice + "      criteria:\n        a: breaks {rule}\n        b: no\n      keep:\n        options: [a]\n        threshold: 0.5\n", []string{`node "screen".criteria.a`, "{rule}", "only replaced in instructions"}},
		{"criteria beside governs", "\n    - name: screen\n      job: ask\n      with: system-one\n      preset: governs\n" + choiceCriteria, []string{`node "screen"`, "criteria can't be set beside a preset"}},
		{"choice without keep", choice + choiceCriteria, []string{`node "screen"`, "keep.options is required"}},
		{"score without keep", score + scoreCriteria, []string{`node "screen"`, "keep.min is required"}},
		{"choice without options", choice + choiceCriteria + "      keep:\n        threshold: 0.5\n", []string{`node "screen".keep`, "options is required"}},
		{"choice without threshold", choice + choiceCriteria + "      keep:\n        options: [breaks]\n", []string{`node "screen".keep`, "threshold is required"}},
		{"threshold on score", score + scoreCriteria + "      keep:\n        min: loosely\n        threshold: 0.5\n", []string{`node "screen".keep`, `"threshold"`, "not allowed", "min, top_k"}},
		{"min on choice", choice + choiceCriteria + "      keep:\n        options: [breaks]\n        threshold: 0.5\n        min: breaks\n", []string{`node "screen".keep`, `"min"`, "not allowed"}},
		{"options on noul", screenNode + "      type: noul\n      keep:\n        threshold: 0.3\n        options: [a]\n", []string{`node "screen".keep`, `"options"`, "not allowed"}},
		{"keep not a mapping on score", score + scoreCriteria + "      keep: directly\n", []string{`node "screen".keep`, "mapping with min, top_k keys"}},
		{"missing option", choice + choiceCriteria + "      keep:\n        options: [maybe]\n        threshold: 0.5\n", []string{`node "screen".keep.options`, `"maybe" isn't an option`}},
		{"every option", choice + choiceCriteria + "      keep:\n        options: [breaks, follows, unrelated]\n        threshold: 0.5\n", []string{`node "screen".keep.options`, "every option"}},
		{"option kept twice", choice + choiceCriteria + "      keep:\n        options: [breaks, breaks]\n        threshold: 0.5\n", []string{`node "screen".keep.options`, `"breaks" is listed twice`}},
		{"no options listed", choice + choiceCriteria + "      keep:\n        options: []\n        threshold: 0.5\n", []string{`node "screen".keep.options`, "non-empty list"}},
		{"missing level", score + scoreCriteria + "      keep:\n        min: fully\n", []string{`node "screen".keep.min`, `"fully" isn't a level`}},
		{"lowest level", score + scoreCriteria + "      keep:\n        min: none\n", []string{`node "screen".keep.min`, "lowest level"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseFromYAML(t, "", pipelineWith(tt.yaml))
			if err == nil {
				t.Fatal("expected an error, got nil")
			}

			for _, want := range tt.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not contain %q", err, want)
				}
			}
		})
	}
}
