package decisions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
)

const Model = "openai/gpt-6-luna-decisions"
const MaxQuestions = 200
const MaxChoices = 255

type Question struct {
	Type         string `json:"type"`
	Instructions string `json:"instructions"`
	Criteria     any    `json:"criteria"`
}

type Request struct {
	State     any                 `json:"state"`
	Questions map[string]Question `json:"questions"`
	LogicalID string              `json:"-"`
}

type Answer struct {
	Type          string             `json:"type"`
	Choice        string             `json:"choice,omitempty"`
	Noul          *float64           `json:"noul,omitempty"`
	Score         *float64           `json:"score,omitempty"`
	Probabilities map[string]float64 `json:"probabilities,omitempty"`
}

type Response struct {
	Answers  map[string]Answer `json:"answers"`
	ID       string            `json:"id"`
	Model    string            `json:"model"`
	Provider string            `json:"provider"`
	Usage    struct {
		Cost         json.Number `json:"cost"`
		InputTokens  *int        `json:"input_tokens"`
		OutputTokens *int        `json:"output_tokens"`
	} `json:"usage"`
	InvocationID string `json:"-"`
}

type Provider interface {
	Decide(context.Context, Request) (Response, error)
}

var ErrInvalidResponse = errors.New("decisions: invalid or incomplete response")
var ErrOutcomeUnknown = errors.New("decisions: provider outcome unknown; do not replay automatically")

type HTTPError struct{ Status int }

func (e *HTTPError) Error() string { return fmt.Sprintf("decisions: provider HTTP %d", e.Status) }

func (r Request) Validate() error {
	if r.State == nil || len(r.Questions) == 0 || len(r.Questions) > MaxQuestions {
		return errors.New("decisions: state and 1..200 questions are required")
	}
	for name, q := range r.Questions {
		if name == "" || q.Instructions == "" {
			return errors.New("decisions: invalid question")
		}
		switch q.Type {
		case "choice":
			criteria, ok := q.Criteria.(map[string]string)
			if !ok || len(criteria) < 2 || len(criteria) > MaxChoices {
				return errors.New("decisions: choice requires 2..255 closed criteria")
			}
		case "noul":
			criteria, ok := q.Criteria.(map[string]string)
			if !ok || len(criteria) != 2 || criteria["true"] == "" || criteria["false"] == "" {
				return errors.New("decisions: noul requires true/false criteria")
			}
		default:
			return errors.New("decisions: unsupported question type")
		}
	}
	return nil
}

func (r Response) Validate(request Request) error {
	if len(r.Answers) != len(request.Questions) || r.Model == "" {
		return ErrInvalidResponse
	}
	for name, q := range request.Questions {
		a, ok := r.Answers[name]
		if !ok || a.Type != q.Type {
			return ErrInvalidResponse
		}
		if q.Type == "noul" {
			if a.Noul == nil || !probability(*a.Noul) {
				return ErrInvalidResponse
			}
			continue
		}
		allowed := q.Criteria.(map[string]string)
		if _, ok := allowed[a.Choice]; !ok || len(a.Probabilities) != len(allowed) {
			return ErrInvalidResponse
		}
		total := 0.0
		for choice := range allowed {
			p, ok := a.Probabilities[choice]
			if !ok || !probability(p) {
				return ErrInvalidResponse
			}
			total += p
		}
		if math.Abs(total-1) > 0.01 {
			return ErrInvalidResponse
		}
	}
	return nil
}

func probability(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && value >= 0 && value <= 1
}
