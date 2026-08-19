package orchestrator

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"regexp"
	"time"
)

const (
	completionIDPrefix = "cmpl_"
	eventIDPrefix      = "evt_"
)

var validCompletionID = regexp.MustCompile(`^cmpl_[A-Za-z0-9_\-]{1,64}$`)

func NewCompletionID() string {
	return completionIDPrefix + randomHexID()
}

func NewEventID() string {
	return eventIDPrefix + randomHexID()
}

func ValidCompletionID(id string) bool {
	return validCompletionID.MatchString(id)
}

func randomHexID() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return hex.EncodeToString([]byte(fmt.Sprintf("%d", time.Now().UnixNano())))
	}
	return hex.EncodeToString(b)
}
