package imagegenerationformal

type removalProject struct {
	stage, output                      sendPhase
	stagingParent, bound, graph, cut   bool
	stageDue, generationDue, completed bool
	charges                            uint8
}

var projectInputs = []string{
	"stage", "sendStage", "stageReply", "start", "bind", "foreignBind", "output", "sendOutput", "outputReply",
	"stageDeadline", "generationDeadline", "cut", "scheduler", "cleanup", "rollbackScheduler", "rollbackCleanup",
	"purgeStage", "cleanupStage", "confirmStage", "confirmOutput", "complete",
}

func projectStep(s removalProject, input string) (removalProject, bool) {
	switch input {
	case "stage":
		if !s.cut && s.stage == unused {
			s.stage, s.stagingParent = reserved, true
		}
	case "sendStage":
		if !s.cut && s.stage == reserved && s.stagingParent && !s.stageDue {
			s.stage = unknown
		}
	case "stageReply":
		if s.stage == unknown {
			s.stage = terminal
		}
	case "start", "bind":
		if !s.cut && !s.graph && s.charges == 0 && (input == "start" || (s.stagingParent && !s.stageDue && s.stage == terminal)) {
			s.graph, s.bound = true, input == "bind"
		}
	case "output":
		if !s.cut && s.graph && !s.generationDue && s.output == unused {
			s.output = reserved
		}
	case "sendOutput":
		if !s.cut && s.graph && !s.generationDue && s.output == reserved {
			s.output = unknown
		}
	case "outputReply":
		if s.output == unknown {
			s.output = terminal
		}
	case "stageDeadline":
		s.stageDue = s.stagingParent || s.stageDue
	case "generationDeadline":
		s.generationDue = s.graph || s.generationDue
	case "cut":
		s.cut = true
	case "scheduler", "cleanup":
		if s.graph && s.generationDue && (input == "scheduler" || s.cut) {
			s.graph = false
			s.charges++
			if s.bound {
				s.stagingParent = false
			}
			return s, true
		}
	case "purgeStage", "cleanupStage":
		if !s.bound && s.stageDue && (input == "purgeStage" || s.cut) {
			s.stagingParent = false
		}
	case "confirmStage":
		if (!s.stagingParent || (s.bound && s.generationDue) || (!s.bound && s.stageDue)) && (s.stage == terminal || s.stage == reserved) {
			s.stage = closed
		}
	case "confirmOutput":
		if s.generationDue && (s.output == terminal || s.output == reserved) {
			s.output = closed
		}
	case "complete":
		if s.cut && !s.graph && !s.stagingParent && (s.stage == unused || s.stage == closed) && (s.output == unused || s.output == closed) {
			s.completed = true
		}
	}
	return s, false
}

func projectCheck(s removalProject, input string, n removalProject, debit bool) string {
	if (input == "rollbackScheduler" || input == "rollbackCleanup") && (n != s || debit) {
		return "purgeRollback"
	}
	purge := s.graph && s.generationDue && (input == "scheduler" || (input == "cleanup" && s.cut))
	if debit != purge || n.charges > 1 || (n.charges != s.charges) != purge {
		return "oneCharge"
	}
	purgeUnbound := !s.bound && s.stageDue && (input == "purgeStage" || (s.cut && input == "cleanupStage"))
	removeUpload := s.stagingParent && (purgeUnbound || (s.bound && purge))
	if (s.graph && !n.graph) != purge || (s.stagingParent && !n.stagingParent) != removeUpload {
		return "independentPurge"
	}
	if s.cut && (input == "stage" || input == "sendStage" || input == "start" || input == "bind" || input == "output" || input == "sendOutput") && n != s {
		return "cutExcludesAdmissions"
	}
	bindable := input == "bind" && s.stagingParent && !s.stageDue && s.stage == terminal
	if (input == "foreignBind" && s != n) || (!s.bound && n.bound && !bindable) {
		return "sameProjectBind"
	}
	stageDue := s.stageDue
	if s.bound {
		stageDue = s.generationDue
	}
	if !validObligation(s.stage, n.stage, input, "stage", "sendStage", "stageReply", "confirmStage", stageDue) ||
		!validObligation(s.output, n.output, input, "output", "sendOutput", "outputReply", "confirmOutput", s.generationDue) {
		return "preserveEachObligation"
	}
	pending := (s.stage > unused && s.stage < closed) || (s.output > unused && s.output < closed)
	if n.completed != (s.completed || (input == "complete" && s.cut && !s.graph && !s.stagingParent && !pending)) {
		return "allOwnObjects"
	}
	return ""
}

func validObligation(old, next sendPhase, input, reserve, send, reply, confirm string, due bool) bool {
	switch input {
	case reserve:
		return old == next || (!due && old == unused && next == reserved)
	case send:
		return old == next || (!due && old == reserved && next == unknown)
	case reply:
		return old == next || (old == unknown && next == terminal)
	case confirm:
		if due && (old == reserved || old == terminal) {
			return next == closed
		}
	}
	return old == next
}
