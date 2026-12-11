package cron

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
)

var (
	idPattern    = regexp.MustCompile(`^[a-z]+_[0-7][0-9a-hjkmnp-tv-zA-HJKMNP-TV-Z]{25}$`)
	tokenPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)
)

type ToolRequest struct {
	ProjectID    string          `json:"project_id"`
	APIKeyID     string          `json:"api_key_id"`
	ClaimToken   string          `json:"claim_token"`
	Fence        int64           `json:"fence"`
	WorkspaceID  string          `json:"workspace_id"`
	OriginChatID string          `json:"origin_chat_id"`
	AgentID      string          `json:"agent_id"`
	TurnID       string          `json:"turn_id"`
	CallID       string          `json:"call_id"`
	Args         json.RawMessage `json:"args"`
}

type Occurrence struct {
	OccurrenceID      string  `json:"occurrence_id"`
	CronID            string  `json:"cron_id"`
	ProjectID         string  `json:"project_id"`
	APIKeyID          string  `json:"api_key_id"`
	ExecutionAPIKeyID *string `json:"execution_api_key_id"`
	WorkspaceID       string  `json:"workspace_id"`
	OriginChatID      string  `json:"origin_chat_id"`
	ChatID            string  `json:"chat_id"`
	TeamID            string  `json:"team_id"`
	Prompt            string  `json:"prompt"`
	ScheduledAt       string  `json:"scheduled_at"`
	TargetMode        string  `json:"target_mode"`
	Status            string  `json:"status"`
	TurnID            string  `json:"turn_id"`
	DispatchMode      string  `json:"dispatch_mode"`
}

type Admission struct {
	Occurrence
	Outcome string `json:"outcome"`
}

type DeliveryRequest struct {
	LeaseToken string `json:"lease_token"`
}

type DeliveryReceipt struct {
	OccurrenceID string `json:"occurrence_id"`
	Status       string `json:"status"`
	ChatID       string `json:"chat_id"`
	TurnID       string `json:"turn_id"`
	DispatchMode string `json:"dispatch_mode"`
}

type dataEnvelope struct {
	Data json.RawMessage `json:"data"`
}

type Error struct {
	Status int
	Code   string
}

func (e *Error) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("cron service returned status %d (%s)", e.Status, e.Code)
	}
	return fmt.Sprintf("cron service returned status %d", e.Status)
}

var ErrDuplicateAdmission = errors.New("cron occurrence already admitted")

func ValidID(value, prefix string) bool {
	return len(prefix) > 0 && idPattern.MatchString(value) && len(value) == len(prefix)+27 && value[:len(prefix)+1] == prefix+"_"
}

func ValidLeaseToken(value string) bool {
	return tokenPattern.MatchString(value)
}

func validDispatchMode(value string) bool {
	return value == "turn_started" || value == "turn_injected"
}

func (o Occurrence) Validate(expectedOccurrenceID string) error {
	if !ValidID(o.OccurrenceID, "occ") || o.OccurrenceID != expectedOccurrenceID ||
		!ValidID(o.CronID, "cron") || !ValidID(o.ProjectID, "prj") || !ValidID(o.APIKeyID, "key") ||
		!ValidID(o.WorkspaceID, "wsp") || !ValidID(o.OriginChatID, "cht") ||
		!ValidID(o.ChatID, "cht") || !ValidID(o.TeamID, "team") {
		return errors.New("invalid occurrence identity")
	}
	if o.ExecutionAPIKeyID != nil && !ValidID(*o.ExecutionAPIKeyID, "key") {
		return errors.New("invalid occurrence execution key")
	}
	if o.ScheduledAt == "" || (o.TargetMode != "same_chat" && o.TargetMode != "new_chat") || o.Status == "" {
		return errors.New("invalid occurrence data")
	}
	if o.Status == "dispatching" && o.ExecutionAPIKeyID != nil {
		return errors.New("invalid occurrence execution key")
	}
	if o.Status == "admitted" || o.Status == "delivered" {
		if o.ExecutionAPIKeyID == nil || !ValidID(o.TurnID, "cmpl") || !validDispatchMode(o.DispatchMode) {
			return errors.New("invalid occurrence admission")
		}
	}
	if o.Status != "admitted" && o.Status != "delivered" && o.Prompt == "" {
		return errors.New("invalid occurrence data")
	}
	return nil
}
