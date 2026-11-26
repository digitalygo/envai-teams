package scenariohttp

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strings"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/scenario"
)

type Engine interface {
	Register(scenario.Binding) (scenario.Report, error)
	Get(string) (scenario.Report, error)
	Delete(string) error
	Release(string, string) error
}

type controller struct {
	engine Engine
	active func(string) bool
}

var runIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)

func New(engine Engine, token string, active func(string) bool) (http.Handler, error) {
	if engine == nil || len(token) < 32 || strings.TrimSpace(token) != token {
		return nil, errors.New("scenario controller requires an engine and a token of at least 32 characters")
	}
	c := &controller{engine: engine, active: active}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /runs", c.create)
	mux.HandleFunc("PUT /runs/{run_id}", c.put)
	mux.HandleFunc("GET /runs/{run_id}", c.get)
	mux.HandleFunc("DELETE /runs/{run_id}", c.remove)
	mux.HandleFunc("POST /runs/{run_id}/barriers/{barrier}/release", c.release)
	expected := sha256.Sum256([]byte("Bearer " + token))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		actual := sha256.Sum256([]byte(r.Header.Get("Authorization")))
		if subtle.ConstantTimeCompare(actual[:], expected[:]) != 1 {
			writeError(w, http.StatusUnauthorized, "unauthenticated", "scenario controller token required")
			return
		}
		if r.Header.Get("Origin") != "" {
			writeError(w, http.StatusForbidden, "origin_forbidden", "scenario controls do not accept browser origins")
			return
		}
		mux.ServeHTTP(w, r)
	}), nil
}

func (c *controller) create(w http.ResponseWriter, r *http.Request) {
	if !contentType(r, "application/json") {
		writeError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "use application/json")
		return
	}
	raw, err := readBody(w, r)
	if err != nil {
		respondError(w, err)
		return
	}
	binding, err := decodeBinding(raw)
	if err != nil {
		respondError(w, err)
		return
	}
	c.register(w, binding)
}

func (c *controller) put(w http.ResponseWriter, r *http.Request) {
	if !contentType(r, "application/json", "application/yaml", "text/yaml", "application/x-yaml") {
		writeError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "use application/json or application/yaml")
		return
	}
	query := r.URL.Query()
	for key, values := range query {
		if (key != "project_id" && key != "api_key_id" && key != "workspace_id" && key != "chat_id") || len(values) != 1 {
			respondError(w, fmt.Errorf("%w: unsupported or repeated binding parameter", scenario.ErrInvalid))
			return
		}
	}
	raw, err := readBody(w, r)
	if err != nil {
		respondError(w, err)
		return
	}
	manifest, err := scenario.Parse(raw)
	if err != nil {
		respondError(w, err)
		return
	}
	c.register(w, scenario.Binding{RunID: r.PathValue("run_id"), ProjectID: query.Get("project_id"), APIKeyID: query.Get("api_key_id"), WorkspaceID: query.Get("workspace_id"), ChatID: query.Get("chat_id"), Scenario: manifest})
}

func (c *controller) register(w http.ResponseWriter, binding scenario.Binding) {
	if !runIDPattern.MatchString(binding.RunID) {
		respondError(w, fmt.Errorf("%w: run_id must be a path-safe identifier of at most 128 characters", scenario.ErrInvalid))
		return
	}
	if c.active != nil && c.active(binding.ChatID) {
		respondError(w, fmt.Errorf("%w: chat has an active turn", scenario.ErrConflict))
		return
	}
	report, err := c.engine.Register(binding)
	if err != nil {
		respondError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, report)
}

func (c *controller) get(w http.ResponseWriter, r *http.Request) {
	report, err := c.engine.Get(r.PathValue("run_id"))
	if err != nil {
		respondError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (c *controller) remove(w http.ResponseWriter, r *http.Request) {
	report, err := c.engine.Get(r.PathValue("run_id"))
	if err == nil && c.active != nil && c.active(report.ChatID) {
		err = fmt.Errorf("%w: cancel the active turn and wait for its terminal event before deleting the run", scenario.ErrConflict)
	}
	if err == nil {
		err = c.engine.Delete(report.RunID)
	}
	if err != nil {
		respondError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (c *controller) release(w http.ResponseWriter, r *http.Request) {
	if err := c.engine.Release(r.PathValue("run_id"), r.PathValue("barrier")); err != nil {
		respondError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func decodeBinding(raw []byte) (scenario.Binding, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	start, err := decoder.Token()
	if err != nil || start != json.Delim('{') {
		return scenario.Binding{}, fmt.Errorf("%w: registration must be a JSON object", scenario.ErrInvalid)
	}
	var binding scenario.Binding
	var manifest json.RawMessage
	seen := make(map[string]bool)
	for decoder.More() {
		keyToken, err := decoder.Token()
		if err != nil {
			return binding, fmt.Errorf("%w: malformed registration", scenario.ErrInvalid)
		}
		key, ok := keyToken.(string)
		if !ok || seen[key] {
			return binding, fmt.Errorf("%w: duplicate registration field", scenario.ErrInvalid)
		}
		seen[key] = true
		var target any
		switch key {
		case "run_id":
			target = &binding.RunID
		case "project_id":
			target = &binding.ProjectID
		case "api_key_id":
			target = &binding.APIKeyID
		case "workspace_id":
			target = &binding.WorkspaceID
		case "chat_id":
			target = &binding.ChatID
		case "scenario":
			target = &manifest
		default:
			return binding, fmt.Errorf("%w: unknown registration field", scenario.ErrInvalid)
		}
		if err := decoder.Decode(target); err != nil {
			return binding, fmt.Errorf("%w: invalid registration field", scenario.ErrInvalid)
		}
	}
	if end, err := decoder.Token(); err != nil || end != json.Delim('}') {
		return binding, fmt.Errorf("%w: malformed registration", scenario.ErrInvalid)
	}
	if _, err := decoder.Token(); err != io.EOF {
		return binding, fmt.Errorf("%w: registration has trailing data", scenario.ErrInvalid)
	}
	binding.Scenario, err = scenario.Parse(manifest)
	return binding, err
}

func contentType(r *http.Request, allowed ...string) bool {
	value, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil {
		return false
	}
	for _, candidate := range allowed {
		if value == candidate {
			return true
		}
	}
	return false
}

func readBody(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	return io.ReadAll(http.MaxBytesReader(w, r.Body, scenario.MaxManifestBytes+4096))
}

func respondError(w http.ResponseWriter, err error) {
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "body_too_large", "scenario registration is too large")
	case errors.Is(err, scenario.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, scenario.ErrConflict):
		writeError(w, http.StatusConflict, "conflict", err.Error())
	case errors.Is(err, scenario.ErrLimit):
		writeError(w, http.StatusTooManyRequests, "limit_exceeded", err.Error())
	case errors.Is(err, scenario.ErrInvalid):
		writeError(w, http.StatusBadRequest, "invalid_scenario", err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "internal_error", "scenario controller failed")
	}
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
