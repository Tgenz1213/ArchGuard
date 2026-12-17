package inference

import (
	"context"
	"errors"
)

// Asker answers named questions about one text in a single call, with each answer and the usage the server reported.
type Asker interface {
	Ask(ctx context.Context, state string, questions map[string]Question) (AskReply, error)
}

const (
	QuestionNoul   = "noul"
	QuestionChoice = "choice"
	QuestionScore  = "score"
)

// Question is one question of a call. Options are a choice question's names and descriptions; Levels are a score question's scale, lowest first.
type Question struct {
	Type         string
	Instructions string
	Options      map[string]string
	Levels       []Level
}

type Level struct {
	Name        string
	Description string
}

// Answer holds the field of its question's type: Yes for noul, Probabilities by option name for choice, Score from 0 to the top level's number for score.
type Answer struct {
	Yes           float64
	Probabilities map[string]float64
	Score         float64
}

// Retries counts the requests sent after the first, and is set when Ask fails too.
type AskReply struct {
	Answers map[string]Answer
	Usage   Usage
	Retries int
}

// An Asker's error matches these with errors.Is, so callers never depend on which model answered. A rejected key stops the whole check, since no retry or pass-through fixes it.
var (
	ErrKeyRejected   = errors.New("api key rejected")
	ErrInputTooLarge = errors.New("input too large")
)
