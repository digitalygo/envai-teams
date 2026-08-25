package orchestrator

import (
	"encoding/json"
	"strings"
)

// orderedJSON serializes an arbitrary nested value with object keys sorted in
// lexicographic order. Tool arguments are flat enough that a recursive form
// keeps the fingerprint deterministic even when values are objects or arrays.
func orderedJSON(v any) string {
	switch t := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		keys = sortStrings(keys)
		var sb strings.Builder
		sb.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				sb.WriteByte(',')
			}
			sb.WriteString(jsonString(k))
			sb.WriteByte(':')
			sb.WriteString(orderedJSON(t[k]))
		}
		sb.WriteByte('}')
		return sb.String()
	case []any:
		parts := make([]string, len(t))
		for i, e := range t {
			parts[i] = orderedJSON(e)
		}
		return "[" + strings.Join(parts, ",") + "]"
	case string:
		return jsonString(t)
	case bool:
		if t {
			return "true"
		}
		return "false"
	case nil:
		return "null"
	default:
		return jsonMarshalValue(v)
	}
}

// jsonString renders one string with JSON escaping and quotes.
func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// jsonMarshalValue renders a scalar (number, null) through the json encoder.
func jsonMarshalValue(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "null"
	}
	return string(b)
}

// sortStrings returns a copy of src sorted lexicographically.
func sortStrings(src []string) []string {
	out := append([]string(nil), src...)
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			tmp := out[j]
			out[j] = out[j-1]
			out[j-1] = tmp
		}
	}
	return out
}

// loopEscalateAfter is the number of consecutive loop detections before a
// turn is force-stopped. The first detection only injects a steering warning.
// The counters reset at every new turn.
const loopEscalateAfter = 2

// loopWarningMessage is injected into the agent history on the first loop
// detection, giving the model a chance to self-correct before force-stop.
const loopWarningMessage = "You appear to be in a loop: you are repeating the same operations without concluding. Stop repeating tool calls, summarize what you have already gathered, and produce the final message."

// toolFingerprint returns a stable key for a tool call from its name and raw
// arguments JSON. Arguments are canonicalized so key order does not matter;
// unparsable arguments fall back to the raw string so the fingerprint is still
// deterministic for ill-formed calls.
func toolFingerprint(name, args string) string {
	if parsed, err := ParseToolArguments(args); err == nil {
		return name + "::" + orderedJSON(parsed)
	}
	return name + "::" + args
}

// hasRepeatedPattern reports whether the tail of h ends with a contiguous
// pattern of length 1, 2 or 3 repeated minReps times. Example:
// [wiki_ls, list, wiki_ls, list, wiki_ls, list] is a length-2 pattern
// repeated 3 times. A nil/empty h returns false.
func hasRepeatedPattern(h []string, minReps int) bool {
	if len(h) == 0 || minReps < 1 {
		return false
	}
	for plen := 1; plen <= 3; plen++ {
		n := plen * minReps
		if len(h) < n {
			continue
		}
		start := len(h) - n
		ok := true
		for i := start + plen; i < len(h); i++ {
			if h[i] != h[i-plen] {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// dedupToolHistory removes old duplicate tool-result messages while preserving
// their preceding empty assistant message pairing: for each distinct tool
// result content the last keepLast occurrences are kept and older ones
// dropped, atomically with the empty assistant message that carried the
// corresponding tool call. The most recent tool result in the tail is never
// removed regardless of count. All other messages are preserved.
func dedupToolHistory(history []Message, keepLast int) []Message {
	if keepLast < 1 || len(history) == 0 {
		return history
	}
	// The most recent tool result is the one just appended; it is never the
	// target of a deduplication regardless of how many earlier occurrences
	// exist, so it is excluded below.
	liveTail := len(history)
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Role == "tool" {
			liveTail = i
			break
		}
	}
	counts := map[string]int{}
	for i := 0; i < liveTail; i++ {
		if history[i].Role == "tool" {
			counts[history[i].Content]++
		}
	}
	remove := map[int]bool{}
	seen := map[string]int{}
	for i := 0; i < liveTail; i++ {
		m := history[i]
		if m.Role != "tool" {
			continue
		}
		seen[m.Content]++
		if counts[m.Content]-seen[m.Content] >= keepLast {
			remove[i] = true
			if i > 0 && history[i-1].Role == "assistant" && history[i-1].Content == "" {
				remove[i-1] = true
			}
		}
	}
	if len(remove) == 0 {
		return history
	}
	out := make([]Message, 0, len(history)-len(remove))
	for i, m := range history {
		if !remove[i] {
			out = append(out, m)
		}
	}
	return out
}

// purgeOldToolErrors removes tool results whose content is the structured
// error marker (a JSON object whose content starts with the "error" key) once
// at least after messages of any role follow them, atomically with their
// preceding empty assistant message. Recent errors are kept so the model can
// still react to them.
func purgeOldToolErrors(history []Message, after int) []Message {
	if len(history) == 0 {
		return history
	}
	remove := map[int]bool{}
	n := len(history)
	for i := 0; i < n; i++ {
		m := history[i]
		if m.Role != "tool" {
			continue
		}
		if !strings.HasPrefix(m.Content, `{"error":`) {
			continue
		}
		if n-1-i < after {
			continue
		}
		remove[i] = true
		if i > 0 && history[i-1].Role == "assistant" && history[i-1].Content == "" {
			remove[i-1] = true
		}
	}
	if len(remove) == 0 {
		return history
	}
	out := make([]Message, 0, len(history)-len(remove))
	for i, m := range history {
		if !remove[i] {
			out = append(out, m)
		}
	}
	return out
}
