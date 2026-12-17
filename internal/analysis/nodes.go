package analysis

import (
	"github.com/tgenz1213/archguard/internal/analysis/node"
	"github.com/tgenz1213/archguard/internal/config"
	"github.com/tgenz1213/archguard/internal/index"
	"github.com/tgenz1213/archguard/internal/inference"
)

// Askers gives each ask node the asker for the server, model and timeout it names.
type Askers interface {
	ForNode(n config.Node) inference.Asker
}

// BuildPipeline returns the nodes that choose candidates; the judge node is the engine's own judging step.
func BuildPipeline(settings []config.Node, store index.VectorStore, embed inference.Embedder, askers Askers) []node.Node {
	var nodes []node.Node

	for _, s := range settings {
		switch s.Job {
		case config.JobRank:
			nodes = append(nodes, rankNode(s, store, embed))
		case config.JobAsk:
			nodes = append(nodes, askNode(s, askers.ForNode(s)))
		}
	}

	return nodes
}

func rankNode(s config.Node, store index.VectorStore, embed inference.Embedder) node.Node {
	n := node.NewCosineNode(store, embed, s.Threshold, s.TopK)
	n.Name = s.Name
	n.FailOnError = s.OnError == config.OnErrorFail

	return n
}

func askNode(s config.Node, asker inference.Asker) node.Node {
	newNode := node.NewAskNode
	if s.Question.ForEach == config.ForEachADR {
		newNode = node.NewADRAskNode
	}

	n := newNode(asker, s.Question.Instructions, askedQuestion(s), s.Threshold, s.TopK)
	n.Name = s.Name
	n.FailOnError = s.OnError == config.OnErrorFail
	n.MinName = s.KeepMin

	return n
}

func askedQuestion(s config.Node) node.Question {
	var levels []inference.Level
	for _, level := range s.Question.Levels {
		levels = append(levels, inference.Level{Name: level.Name, Description: level.Description})
	}

	return node.Question{Type: s.Question.Type, Options: s.Question.Options, Levels: levels, Keep: s.KeepOptions}
}
