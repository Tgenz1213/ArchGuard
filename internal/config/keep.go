package config

import (
	"fmt"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// A one-entry criteria can't tell candidates apart. Score stops at hosted Jev's 10 levels, not Kev's 255, so one pipeline runs on both.
const (
	minCriteria   = 2
	maxOptions    = 255
	maxLevels     = 10
	nearestLevel  = 0.5
	criteriaUsage = "placeholders are only replaced in instructions"
)

var keepKeysForType = map[string][]string{
	QuestionNoul:   {"threshold", "top_k"},
	QuestionChoice: {"options", "threshold", "top_k"},
	QuestionScore:  {"min", "top_k"},
}

var requiredKeepKeys = map[string][]string{
	QuestionNoul:   {"threshold"},
	QuestionChoice: {"options", "threshold"},
	QuestionScore:  {"min"},
}

func (n *Node) decodeCriteria(prefix string, fields map[string]yaml.Node) error {
	value, ok := fields["criteria"]

	switch n.Question.Type {
	case QuestionChoice:
		if !ok {
			return fmt.Errorf("%s: criteria is required for type: choice", prefix)
		}

		return n.decodeOptions(prefix+".criteria", resolveAlias(&value))
	case QuestionScore:
		if !ok {
			return fmt.Errorf("%s: criteria is required for type: score", prefix)
		}

		return n.decodeLevels(prefix+".criteria", resolveAlias(&value))
	default:
		if ok {
			return fmt.Errorf("%s: criteria isn't allowed for type: %s", prefix, n.Question.Type)
		}

		return nil
	}
}

func (n *Node) decodeOptions(prefix string, value *yaml.Node) error {
	if value.Kind != yaml.MappingNode {
		return fmt.Errorf("%s: must be a mapping of option names to descriptions", prefix)
	}

	count := len(value.Content) / 2
	if count < minCriteria || count > maxOptions {
		return fmt.Errorf("%s: has %d options, must have %d to %d", prefix, count, minCriteria, maxOptions)
	}

	options := make(map[string]string, count)
	for i := 0; i < len(value.Content); i += 2 {
		name, description, err := decodeCriterion(prefix, value.Content[i], value.Content[i+1])
		if err != nil {
			return err
		}

		if _, repeated := options[name]; repeated {
			return fmt.Errorf("%s: option %q is listed twice", prefix, name)
		}

		options[name] = description
	}

	n.Question.Options = options

	return nil
}

func (n *Node) decodeLevels(prefix string, value *yaml.Node) error {
	if value.Kind != yaml.SequenceNode {
		return fmt.Errorf("%s: must be a list of levels, lowest first, each written as name: description", prefix)
	}

	if count := len(value.Content); count < minCriteria || count > maxLevels {
		return fmt.Errorf("%s: has %d levels, must have %d to %d", prefix, count, minCriteria, maxLevels)
	}

	levels := make([]Level, 0, len(value.Content))
	for i, item := range value.Content {
		item = resolveAlias(item)
		if item.Kind != yaml.MappingNode || len(item.Content) != 2 {
			return fmt.Errorf("%s[%d]: must be one name: description pair", prefix, i)
		}

		name, description, err := decodeCriterion(prefix, item.Content[0], item.Content[1])
		if err != nil {
			return err
		}

		if slices.ContainsFunc(levels, func(l Level) bool { return l.Name == name }) {
			return fmt.Errorf("%s: level %q is listed twice", prefix, name)
		}

		levels = append(levels, Level{Name: name, Description: description})
	}

	n.Question.Levels = levels

	return nil
}

func decodeCriterion(prefix string, key, value *yaml.Node) (string, string, error) {
	key, value = resolveAlias(key), resolveAlias(value)

	var name string
	if key.Tag != "!!str" || key.Decode(&name) != nil || name == "" {
		return "", "", fmt.Errorf("%s: %q must be a non-empty name, written as text", prefix, key.Value)
	}

	description, err := decodeString(prefix, name, value)
	if err != nil {
		return "", "", err
	}

	for _, text := range []string{name, description} {
		if match := placeholderPattern.FindString(text); match != "" {
			return "", "", fmt.Errorf("%s.%s: %s isn't allowed in criteria; %s", prefix, name, match, criteriaUsage)
		}
	}

	return name, description, nil
}

func (n *Node) decodeKeep(prefix string, fields map[string]yaml.Node) error {
	_, hasPreset := fields["preset"]
	required := requiredKeepKeys[n.Question.Type]

	value, ok := fields["keep"]
	if !ok {
		if hasPreset {
			return nil
		}

		return fmt.Errorf("%s: keep.%s is required without a preset", prefix, required[0])
	}

	keepPrefix := prefix + ".keep"
	allowed := keepKeysForType[n.Question.Type]

	keep := resolveAlias(&value)
	if keep.Kind != yaml.MappingNode {
		return fmt.Errorf("%s: must be a mapping with %s keys", keepPrefix, strings.Join(allowed, ", "))
	}

	keepFields, err := decodeFields(keepPrefix, keep)
	if err != nil {
		return err
	}

	if err := checkKeys(keepPrefix, keepFields, allowed); err != nil {
		return err
	}

	if !hasPreset {
		for _, key := range required {
			if _, set := keepFields[key]; !set {
				return fmt.Errorf("%s: %s is required without a preset", keepPrefix, key)
			}
		}
	}

	return n.decodeKeepFields(keepPrefix, keepFields)
}

func (n *Node) decodeKeepFields(prefix string, fields map[string]yaml.Node) error {
	if value, ok := fields["threshold"]; ok {
		threshold, err := decodeThreshold(prefix, resolveAlias(&value))
		if err != nil {
			return err
		}

		n.Threshold = *threshold
	}

	if value, ok := fields["options"]; ok {
		if err := n.decodeKeepOptions(prefix+".options", resolveAlias(&value)); err != nil {
			return err
		}
	}

	if value, ok := fields["min"]; ok {
		if err := n.decodeKeepMin(prefix, &value); err != nil {
			return err
		}
	}

	if value, ok := fields["top_k"]; ok {
		topK, err := decodeTopK(prefix, resolveAlias(&value))
		if err != nil {
			return err
		}

		n.TopK = *topK
	}

	return nil
}

// Keeping every option would keep every candidate, since an answer's probabilities add up to about 1.
func (n *Node) decodeKeepOptions(prefix string, value *yaml.Node) error {
	if value.Kind != yaml.SequenceNode || len(value.Content) == 0 {
		return fmt.Errorf("%s: must be a non-empty list of option names from criteria", prefix)
	}

	kept := make([]string, 0, len(value.Content))
	for _, item := range value.Content {
		item = resolveAlias(item)

		var name string
		if item.Tag != "!!str" || item.Decode(&name) != nil {
			return fmt.Errorf("%s: %q must be an option name from criteria", prefix, item.Value)
		}

		if _, ok := n.Question.Options[name]; !ok {
			return fmt.Errorf("%s: %q isn't an option in criteria", prefix, name)
		}

		if slices.Contains(kept, name) {
			return fmt.Errorf("%s: %q is listed twice", prefix, name)
		}

		kept = append(kept, name)
	}

	if len(kept) == len(n.Question.Options) {
		return fmt.Errorf("%s: lists every option, which would keep every ADR; leave out the options that mean an ADR isn't worth judging", prefix)
	}

	n.KeepOptions = kept

	return nil
}

// The lowest level would keep every candidate, since no score falls below it.
func (n *Node) decodeKeepMin(prefix string, value *yaml.Node) error {
	name, err := decodeString(prefix, "min", value)
	if err != nil {
		return err
	}

	level := slices.IndexFunc(n.Question.Levels, func(l Level) bool { return l.Name == name })
	if level < 0 {
		return fmt.Errorf("%s.min: %q isn't a level in criteria", prefix, name)
	}

	if level == 0 {
		return fmt.Errorf("%s.min: %q is the lowest level, which would keep every ADR; name a higher level", prefix, name)
	}

	n.KeepMin = name
	n.Threshold = float64(level) - nearestLevel

	return nil
}
