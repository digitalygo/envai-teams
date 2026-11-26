package scenario

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

const MaxRuns = 64

var (
	ErrNotFound = errors.New("scenario: not found")
	ErrConflict = errors.New("scenario: conflict")
	ErrLimit    = errors.New("scenario: limit exceeded")
	ErrFailed   = errors.New("scenario: assertion failed")
)

type Binding struct {
	RunID       string   `json:"run_id"`
	ProjectID   string   `json:"project_id"`
	APIKeyID    string   `json:"api_key_id"`
	WorkspaceID string   `json:"workspace_id"`
	ChatID      string   `json:"chat_id"`
	Scenario    Scenario `json:"scenario"`
}

type Failure struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	TurnIndex int    `json:"turn_index"`
	LaneID    string `json:"lane_id,omitempty"`
	StepIndex int    `json:"step_index"`
}

func (f *Failure) Error() string {
	return fmt.Sprintf("scenario: %s: turn %d lane %q step %d: %s", f.Code, f.TurnIndex, f.LaneID, f.StepIndex, f.Message)
}

func (f *Failure) Unwrap() error { return ErrFailed }

type Report struct {
	RunID            string       `json:"run_id"`
	ProjectID        string       `json:"project_id"`
	APIKeyID         string       `json:"api_key_id"`
	WorkspaceID      string       `json:"workspace_id"`
	ChatID           string       `json:"chat_id"`
	ScenarioName     string       `json:"scenario_name,omitempty"`
	Status           string       `json:"status"`
	ConsumedSteps    int          `json:"consumed_steps"`
	PendingSteps     int          `json:"pending_steps"`
	InFlight         int          `json:"in_flight"`
	Failure          *Failure     `json:"failure,omitempty"`
	Turns            []TurnReport `json:"turns"`
	ReleasedBarriers []string     `json:"released_barriers"`
}

type TurnReport struct {
	Index    int          `json:"index"`
	OriginID string       `json:"origin_id,omitempty"`
	Status   string       `json:"status"`
	Lanes    []LaneReport `json:"lanes"`
}

type LaneReport struct {
	ID            string       `json:"id"`
	Purpose       string       `json:"purpose"`
	Agent         string       `json:"agent,omitempty"`
	InstanceID    string       `json:"instance_id,omitempty"`
	ConsumedSteps int          `json:"consumed_steps"`
	PendingSteps  int          `json:"pending_steps"`
	InFlight      int          `json:"in_flight"`
	Steps         []StepReport `json:"steps"`
}

type StepReport struct {
	Index   int    `json:"index"`
	Status  string `json:"status"`
	Outcome string `json:"outcome,omitempty"`
}

type owner struct{ project, workspace, chat string }

type Engine struct {
	mu       sync.Mutex
	runs     map[string]*runState
	owners   map[owner]*runState
	recorder usage.Recorder
	account  string
}

type runState struct {
	binding  Binding
	turns    []turnState
	origins  map[string]int
	nextTurn int
	inFlight int
	failure  *Failure
	failed   chan struct{}
	barriers map[string]*barrier
}

type turnState struct {
	origin string
	root   string
	lanes  []laneState
}

type laneState struct {
	instance string
	nextStep int
	inFlight bool
	steps    []StepReport
}

type barrier struct {
	released bool
	done     chan struct{}
}

func NewEngine() *Engine {
	return &Engine{runs: make(map[string]*runState), owners: make(map[owner]*runState)}
}

func (e *Engine) SetUsageRecorder(recorder usage.Recorder, account string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.recorder, e.account = recorder, account
}

func (e *Engine) Register(binding Binding) (Report, error) {
	for name, value := range map[string]string{"run_id": binding.RunID, "project_id": binding.ProjectID, "api_key_id": binding.APIKeyID, "workspace_id": binding.WorkspaceID, "chat_id": binding.ChatID} {
		if !validBindingID(value) {
			return Report{}, fmt.Errorf("%w: invalid %s", ErrInvalid, name)
		}
	}
	if err := Validate(binding.Scenario); err != nil {
		return Report{}, err
	}
	encoded, err := json.Marshal(binding.Scenario)
	if err != nil {
		return Report{}, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if len(encoded) > MaxManifestBytes {
		return Report{}, fmt.Errorf("%w: manifest is too large", ErrLimit)
	}
	var copied Scenario
	if err := json.Unmarshal(encoded, &copied); err != nil {
		return Report{}, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	for ti, turn := range binding.Scenario.Turns {
		for li, lane := range turn.Lanes {
			for si, step := range lane.Steps {
				if step.Expect != nil && step.Expect.Tools != nil && len(step.Expect.Tools) == 0 {
					copied.Turns[ti].Lanes[li].Steps[si].Expect.Tools = []string{}
				}
			}
		}
	}
	binding.Scenario = copied
	e.mu.Lock()
	defer e.mu.Unlock()
	key := owner{binding.ProjectID, binding.WorkspaceID, binding.ChatID}
	if e.runs[binding.RunID] != nil || e.owners[key] != nil {
		return Report{}, fmt.Errorf("%w: run or chat already registered", ErrConflict)
	}
	if len(e.runs) >= MaxRuns {
		return Report{}, ErrLimit
	}
	run := &runState{binding: binding, turns: make([]turnState, len(binding.Scenario.Turns)), origins: make(map[string]int), failed: make(chan struct{}), barriers: make(map[string]*barrier)}
	for ti, turn := range binding.Scenario.Turns {
		run.turns[ti].lanes = make([]laneState, len(turn.Lanes))
		for li, lane := range turn.Lanes {
			state := &run.turns[ti].lanes[li]
			state.steps = make([]StepReport, len(lane.Steps))
			for si, step := range lane.Steps {
				state.steps[si] = StepReport{Index: si, Status: "pending"}
				if step.WaitFor != "" && run.barriers[step.WaitFor] == nil {
					run.barriers[step.WaitFor] = &barrier{done: make(chan struct{})}
				}
			}
		}
	}
	e.runs[binding.RunID], e.owners[key] = run, run
	return report(run), nil
}

func validBindingID(value string) bool {
	return value != "" && len(value) <= 256 && utf8.ValidString(value) && strings.IndexFunc(value, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) < 0
}

func (e *Engine) Get(runID string) (Report, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	run := e.runs[runID]
	if run == nil {
		return Report{}, ErrNotFound
	}
	return report(run), nil
}

func (e *Engine) Delete(runID string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	run := e.runs[runID]
	if run == nil {
		return ErrNotFound
	}
	if run.inFlight > 0 {
		return fmt.Errorf("%w: run has calls in flight", ErrConflict)
	}
	delete(e.owners, owner{run.binding.ProjectID, run.binding.WorkspaceID, run.binding.ChatID})
	delete(e.runs, runID)
	return nil
}

func (e *Engine) Release(runID, name string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	run := e.runs[runID]
	if run == nil || run.barriers[name] == nil {
		return ErrNotFound
	}
	barrier := run.barriers[name]
	if !barrier.released {
		barrier.released = true
		close(barrier.done)
	}
	return nil
}

func report(run *runState) Report {
	out := Report{RunID: run.binding.RunID, ProjectID: run.binding.ProjectID, APIKeyID: run.binding.APIKeyID, WorkspaceID: run.binding.WorkspaceID, ChatID: run.binding.ChatID, ScenarioName: run.binding.Scenario.Name, Status: "pending", InFlight: run.inFlight, Turns: make([]TurnReport, len(run.turns)), ReleasedBarriers: []string{}}
	if run.failure != nil {
		failure := *run.failure
		out.Failure = &failure
	}
	for ti, state := range run.turns {
		turn := TurnReport{Index: ti, OriginID: state.origin, Status: "pending", Lanes: make([]LaneReport, len(state.lanes))}
		complete := true
		for li, lane := range state.lanes {
			script := run.binding.Scenario.Turns[ti].Lanes[li]
			entry := LaneReport{ID: script.ID, Purpose: script.Purpose, Agent: script.Agent, InstanceID: lane.instance, ConsumedSteps: lane.nextStep, PendingSteps: len(lane.steps) - lane.nextStep, Steps: append([]StepReport(nil), lane.steps...)}
			if lane.inFlight {
				entry.InFlight = 1
				entry.PendingSteps--
			}
			out.ConsumedSteps += entry.ConsumedSteps
			out.PendingSteps += entry.PendingSteps
			complete = complete && entry.PendingSteps == 0 && entry.InFlight == 0
			turn.Lanes[li] = entry
		}
		if state.origin != "" {
			turn.Status = "running"
		}
		if complete {
			turn.Status = "completed"
		}
		if run.failure != nil && run.failure.TurnIndex == ti {
			turn.Status = "failed"
		}
		out.Turns[ti] = turn
	}
	if run.nextTurn > 0 {
		out.Status = "running"
	}
	if out.PendingSteps == 0 && out.InFlight == 0 {
		out.Status = "completed"
	}
	if run.failure != nil {
		out.Status = "failed"
	}
	for name, barrier := range run.barriers {
		if barrier.released {
			out.ReleasedBarriers = append(out.ReleasedBarriers, name)
		}
	}
	sort.Strings(out.ReleasedBarriers)
	return out
}

func fail(run *runState, code, message string, turnIndex int, laneID string, stepIndex int) error {
	if run.failure == nil {
		if len(message) > 1024 {
			message = strings.ToValidUTF8(message[:1024], "")
		}
		run.failure = &Failure{Code: code, Message: message, TurnIndex: turnIndex, LaneID: laneID, StepIndex: stepIndex}
		close(run.failed)
	}
	failure := *run.failure
	return &failure
}
