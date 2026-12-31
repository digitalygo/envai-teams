package orchestrator

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
)

const (
	ClientInferenceSourcePlan    = "chatgpt_plan"
	ClientInferenceSourceProject = "project"
	PlanModelConfigKey           = "smidja_plan_model"
)

var ErrClientInferenceUnavailable = errors.New("orchestrator: client inference unavailable")

type ClientInference struct {
	Source              string
	Model               string
	Provider            StreamingProvider
	ClientToolAllowlist map[string]bool
}

func isNilStreamingProvider(provider StreamingProvider) bool {
	if provider == nil {
		return true
	}
	value := reflect.ValueOf(provider)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}

func (binding *ClientInference) isLivePlan() bool {
	return binding != nil && binding.Source == ClientInferenceSourcePlan && strings.TrimSpace(binding.Model) != "" && !isNilStreamingProvider(binding.Provider)
}

func (binding *ClientInference) hasLiveRelay() bool {
	return binding != nil && !isNilStreamingProvider(binding.Provider)
}

func (binding *ClientInference) IsProductionRelay() bool {
	return binding != nil && binding.ClientToolAllowlist != nil
}

func (st *turnState) exposeClientTools() bool {
	return !st.hasLiveRelay() || st.req.ClientInference.IsProductionRelay()
}

func (st *turnState) permitsRelayClientTool(name string) bool {
	return !st.hasLiveRelay() || st.req.ClientInference.ClientToolAllowlist[name]
}

func (binding *ClientInference) isPlan() bool {
	return binding != nil && binding.Source == ClientInferenceSourcePlan
}

func validateClientInference(binding *ClientInference) error {
	if binding == nil {
		return nil
	}
	switch binding.Source {
	case ClientInferenceSourcePlan:
		if strings.TrimSpace(binding.Model) == "" {
			return fmt.Errorf("%w: plan root model is required", ErrClientInferenceUnavailable)
		}
		if isNilStreamingProvider(binding.Provider) {
			return fmt.Errorf("%w: no live client inference channel", ErrClientInferenceUnavailable)
		}
		return nil
	case ClientInferenceSourceProject:
		return nil
	default:
		return fmt.Errorf("%w: unsupported client inference source %q", ErrClientInferenceUnavailable, binding.Source)
	}
}

func planModelSignal(agent AgentDefinition) (model string, present bool, malformed bool) {
	if agent.Config == nil {
		return "", false, false
	}
	value, present := agent.Config[PlanModelConfigKey]
	if !present {
		return "", false, false
	}
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", true, true
	}
	return text, true, false
}

func (st *turnState) isPlanTurn() bool {
	return st != nil && st.req.ClientInference != nil && st.req.ClientInference.isPlan() && st.req.ClientInference.isLivePlan()
}

func (st *turnState) hasLiveRelay() bool {
	return st != nil && st.req.ClientInference != nil && st.req.ClientInference.hasLiveRelay() && validateClientInference(st.req.ClientInference) == nil
}

func (st *turnState) planChildProvider() StreamingProvider {
	if !st.hasLiveRelay() {
		return nil
	}
	return st.req.ClientInference.Provider
}

func (st *turnState) rootProvider() Provider {
	if st.isPlanTurn() {
		if st.req.PrivacyTurn != nil {
			return wrapPrivacyProvider(st.req.ClientInference.Provider, st.req.PrivacyTurn)
		}
		return st.req.ClientInference.Provider
	}
	return st.provider
}

func hasPlanDescendant(team TeamDefinition) bool {
	for _, member := range team.Subagents() {
		if _, present, _ := planModelSignal(member.Agent); present {
			return true
		}
	}
	return false
}
