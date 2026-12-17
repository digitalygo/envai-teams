package orchestrator

import (
	"context"
	"errors"
	"fmt"
)

var ErrStrictModelUnavailable = errors.New("strict model unavailable")

type modelAvailabilityResolver interface {
	ModelAvailable(context.Context, string) (bool, error)
}

func ResolveStrictOrchestratorModel(ctx context.Context, resolver TeamResolver, requested string, definition AgentDefinition) (string, error) {
	model := requested
	if model == "" {
		model = definition.Model
	}
	if model == "" {
		return "", fmt.Errorf("%w: configure or request an orchestrator model", ErrStrictModelUnavailable)
	}
	availability, ok := resolver.(modelAvailabilityResolver)
	if !ok {
		return "", fmt.Errorf("%w: model availability cannot be verified", ErrStrictModelUnavailable)
	}
	available, err := availability.ModelAvailable(ctx, model)
	if err != nil {
		return "", err
	}
	if !available {
		return "", fmt.Errorf("%w: %s", ErrStrictModelUnavailable, model)
	}
	return model, nil
}

func (rt *Runtime) ValidateStrictOrchestratorModel(ctx context.Context, projectID, workspaceID, chatID, requested string) (string, error) {
	team, err := rt.resolver.ResolveTeam(ctx, projectID, workspaceID, chatID)
	if err != nil {
		return "", err
	}
	return ResolveStrictOrchestratorModel(ctx, rt.resolver, requested, team.Orchestrator)
}

func (rt *Runtime) resolveRootModel(st *turnState, definition AgentDefinition) (string, error) {
	if st.isPlanTurn() {
		return st.req.ClientInference.Model, nil
	}
	if st.req.ExactModel {
		if st.req.RequestedModel == "" {
			return "", errors.New("orchestrator: exact root model is required")
		}
		return st.req.RequestedModel, nil
	}
	if st.req.StrictModel {
		return ResolveStrictOrchestratorModel(st.ctx, rt.resolver, st.req.RequestedModel, definition)
	}
	return rt.resolver.ResolveOrchestratorModel(st.ctx, st.req.RequestedModel, definition)
}
