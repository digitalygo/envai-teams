package protocol

import (
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strconv"
)

var ErrUpgradeRequired = errors.New("protocol: contract version 3 required for new work")
var ErrInvalidSnapshot = errors.New("protocol: incompatible persisted event")

const Legacy = 2
const Current = 3
const Header = "X-Envai-Contract-Version"
const RequiredHeader = "X-Envai-Required-Contract-Version"
const V3Prefix = "/api/v1/atp/v3/"

func Selected(r *http.Request) (int, bool) {
	values := r.Header.Values(Header)
	if len(values) == 0 {
		return Legacy, true
	}
	if len(values) != 1 {
		return 0, false
	}
	switch values[0] {
	case "2":
		return Legacy, true
	case "3":
		return Current, true
	default:
		return 0, false
	}
}

func Acknowledge(w http.ResponseWriter, version int) {
	w.Header().Set(Header, strconv.Itoa(version))
	w.Header().Add("Vary", Header)
}

func LegacyCosts(eventType string, data map[string]any) bool {
	if eventType == "turn.completed" || eventType == "turn.cancelled" || eventType == "turn.failed" {
		if !finiteAmount(data["cost"]) || !finiteAmount(data["chat_cost"]) || !pricedUsage(data["usage"]) || !pricedUsage(data["chat_usage"]) {
			return false
		}
	}
	if eventType == "agent.done" || eventType == "agent.tool.complete" {
		if !pricedUsage(data["usage"]) {
			return false
		}
	}
	for _, key := range []string{"cost", "chat_cost", "cost_usd"} {
		if value, ok := data[key]; ok && !finiteAmount(value) {
			return false
		}
	}
	for _, key := range []string{"usage", "chat_usage"} {
		if value, ok := data[key]; ok && !pricedUsage(value) {
			return false
		}
	}
	return true
}

func pricedUsage(value any) bool {
	fields, ok := value.(map[string]any)
	return ok && finiteAmount(fields["cost_usd"])
}

func finiteAmount(value any) bool {
	var amount float64
	switch number := value.(type) {
	case float64:
		amount = number
	case float32:
		amount = float64(number)
	case int:
		amount = float64(number)
	case int64:
		amount = float64(number)
	case json.Number:
		var err error
		amount, err = number.Float64()
		if err != nil {
			return false
		}
	default:
		return false
	}
	return amount >= 0 && !math.IsNaN(amount) && !math.IsInf(amount, 0)
}
