package inference

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

var (
	toneQuestion  = Question{Type: QuestionChoice, Instructions: "Which applies?", Options: map[string]string{"breaks": "the code breaks it", "follows": "the code follows it", "unrelated": "it doesn't apply"}}
	levelQuestion = Question{Type: QuestionScore, Instructions: "How much does it apply?", Levels: []Level{{Name: "none", Description: "unrelated"}, {Name: "loosely", Description: "touches it"}, {Name: "directly", Description: "governs it"}}}
)

func answeringServer(t *testing.T, body string, request *map[string]json.RawMessage) *SystemOneProvider {
	t.Helper()

	return systemOneServer(t, func(w http.ResponseWriter, r *http.Request) {
		var got struct {
			Questions map[string]json.RawMessage `json:"questions"`
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decoding request: %v", err)
		}

		if request != nil {
			*request = got.Questions
		}

		if _, err := w.Write([]byte(body)); err != nil {
			t.Errorf("writing response: %v", err)
		}
	})
}

func TestSystemOneProvider_AskSendsEachTypeWithItsCriteria(t *testing.T) {
	var sent map[string]json.RawMessage

	provider := answeringServer(t, `{"answers":{"n":{"noul":0.2},"c":{"probabilities":{"breaks":0.7,"follows":0.2,"unrelated":0.1}},"s":{"score":1.4}}}`, &sent)

	reply, err := provider.Ask(t.Context(), "code", map[string]Question{"n": {Type: QuestionNoul, Instructions: "Does it print?"}, "c": toneQuestion, "s": levelQuestion})
	if err != nil {
		t.Fatalf("Ask: %v", err)
	}

	want := map[string]string{
		"n": `{"type":"noul","instructions":"Does it print?"}`,
		"c": `{"type":"choice","instructions":"Which applies?","criteria":{"breaks":"the code breaks it","follows":"the code follows it","unrelated":"it doesn't apply"}}`,
		"s": `{"type":"score","instructions":"How much does it apply?","criteria":[{"none":"unrelated"},{"loosely":"touches it"},{"directly":"governs it"}]}`,
	}
	for name, body := range want {
		if string(sent[name]) != body {
			t.Errorf("question %s sent as %s, want %s", name, sent[name], body)
		}
	}

	if got := reply.Answers["n"].Yes; got != 0.2 {
		t.Errorf("noul answer = %v, want 0.2", got)
	}

	if got := reply.Answers["c"].Probabilities; got["breaks"] != 0.7 || got["follows"] != 0.2 || got["unrelated"] != 0.1 {
		t.Errorf("choice answer = %v, want each option's probability", got)
	}

	if got := reply.Answers["s"].Score; got != 1.4 {
		t.Errorf("score answer = %v, want 1.4", got)
	}
}

func TestSystemOneProvider_AskRejectsABadAnswer(t *testing.T) {
	tests := []struct {
		name     string
		question Question
		body     string
		want     string
	}{
		{"choice without probabilities", toneQuestion, `{"answers":{"a":{"choice":"breaks"}}}`, "has no probabilities"},
		{"choice missing an option", toneQuestion, `{"answers":{"a":{"probabilities":{"breaks":0.7,"follows":0.3}}}}`, `option "unrelated"`},
		{"choice probability null", toneQuestion, `{"answers":{"a":{"probabilities":{"breaks":null,"follows":0.5,"unrelated":0.5}}}}`, `option "breaks"`},
		{"choice probability above 1", toneQuestion, `{"answers":{"a":{"probabilities":{"breaks":1.2,"follows":0,"unrelated":0}}}}`, "outside 0 to 1"},
		{"choice probability below 0", toneQuestion, `{"answers":{"a":{"probabilities":{"breaks":-0.1,"follows":0.6,"unrelated":0.5}}}}`, "outside 0 to 1"},
		{"score missing", levelQuestion, `{"answers":{"a":{"legend":{}}}}`, "has no score"},
		{"score above the top level", levelQuestion, `{"answers":{"a":{"score":2.5}}}`, "outside 0 to 2"},
		{"score below 0", levelQuestion, `{"answers":{"a":{"score":-0.5}}}`, "outside 0 to 2"},
		{"noul above 1", Question{Type: QuestionNoul, Instructions: "q"}, `{"answers":{"a":{"noul":1.5}}}`, "outside 0 to 1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			provider := answeringServer(t, tt.body, nil)

			_, err := provider.Ask(t.Context(), "code", map[string]Question{"a": tt.question})
			if err == nil || !strings.Contains(err.Error(), tt.want) || !strings.Contains(err.Error(), `answer "a"`) {
				t.Errorf("err = %v, want one naming answer \"a\" and %q", err, tt.want)
			}
		})
	}
}

func TestSystemOneProvider_AskClampsARoundingErrorPastEitherEnd(t *testing.T) {
	provider := answeringServer(t, `{"answers":{"top":{"score":2.00000000000009},"bottom":{"score":-1e-12},"yes":{"noul":1.0000000001},"c":{"probabilities":{"breaks":1.0000000001,"follows":0,"unrelated":-1e-12}}}}`, nil)

	reply, err := provider.Ask(t.Context(), "code", map[string]Question{"top": levelQuestion, "bottom": levelQuestion, "yes": {Type: QuestionNoul, Instructions: "q"}, "c": toneQuestion})
	if err != nil {
		t.Fatalf("Ask: %v", err)
	}

	if reply.Answers["top"].Score != 2 || reply.Answers["bottom"].Score != 0 || reply.Answers["yes"].Yes != 1 {
		t.Errorf("answers = %+v, want the scale's ends", reply.Answers)
	}

	if p := reply.Answers["c"].Probabilities; p["breaks"] != 1 || p["unrelated"] != 0 {
		t.Errorf("probabilities = %v, want 1 and 0", p)
	}
}

func TestSystemOneProvider_AskLeavesOutAnswersToQuestionsNotAsked(t *testing.T) {
	provider := answeringServer(t, `{"answers":{"a":{"noul":0.3},"extra":{"score":9}}}`, nil)

	reply, err := provider.Ask(t.Context(), "code", oneNoul)
	if err != nil {
		t.Fatalf("Ask: %v", err)
	}

	if _, ok := reply.Answers["extra"]; ok || len(reply.Answers) != 1 {
		t.Errorf("answers = %+v, want only the asked question's", reply.Answers)
	}
}
