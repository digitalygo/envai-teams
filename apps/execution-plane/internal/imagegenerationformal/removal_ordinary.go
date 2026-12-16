package imagegenerationformal

var ordinaryS3Inputs = []string{
	"reserve", "reserveRollback", "authorize", "nestedPut", "dispatch", "crash", "timeout", "arrive", "reply",
	"cut", "expire", "compensate", "claim", "replace", "expireLease", "deleteFailed", "nestedDelete", "deleted", "absent",
	"finishFirst", "finishSecond", "rollback", "overrun",
}

type ordinaryRemoval struct {
	removalProject
	companyCut, workspaceDone, overrun        bool
	foreignGone, linked, covered, companyDone bool
}

type ordinaryEffect struct {
	debit   bool
	pending string
}

var ordinaryInputs = []string{
	"start", "output", "sendOutput", "outputReply", "generationDeadline", "cut", "cutCompany", "workspaceDone",
	"scheduler", "cleanup", "rollbackScheduler", "rollbackCleanup", "confirmOutput", "failedDelete", "confirmForeign",
	"overrun", "attemptProject", "completeCompany", "missingChild", "oldCompletedChild",
}

func ordinaryStep(s ordinaryRemoval, input string) (ordinaryRemoval, ordinaryEffect) {
	var effect ordinaryEffect
	switch input {
	case "cutCompany":
		s.cut, s.companyCut = true, true
	case "workspaceDone":
		s.workspaceDone = s.cut
	case "overrun":
		s.overrun = s.cut
	case "confirmForeign":
		s.foreignGone = true
	case "attemptProject", "completeCompany", "missingChild", "oldCompletedChild":
		project := input == "attemptProject"
		if !s.cut || (!project && !s.companyCut) {
			break
		}
		childDone := input == "oldCompletedChild" || (input == "completeCompany" && s.completed)
		switch {
		case !s.workspaceDone || (!project && !childDone):
			effect.pending = "dependencies"
		case s.graph:
			effect.pending = "media"
		case !s.covered || s.linked:
			effect.pending = "unconfirmed"
		case project:
			s.completed = true
		default:
			s.companyDone = true
		}
	default:
		s.removalProject, effect.debit = projectStep(s.removalProject, input)
	}
	return s, effect
}

func ordinaryCheck(s ordinaryRemoval, input string, n ordinaryRemoval, effect ordinaryEffect) string {
	if n.linked || n.covered {
		return "noOrdinaryEnrollment"
	}
	if n.completed || n.companyDone {
		return "noOrdinaryCompletion"
	}
	if n.cut != (s.cut || input == "cut" || input == "cutCompany") || n.companyCut != (s.companyCut || input == "cutCompany") ||
		n.workspaceDone != (s.workspaceDone || (s.cut && input == "workspaceDone")) || n.overrun != (s.overrun || (s.cut && input == "overrun")) {
		return "ordinaryCut"
	}
	if n.foreignGone != (s.foreignGone || input == "confirmForeign") {
		return "independentForeignReclaim"
	}
	want := ""
	if s.companyCut && (input == "missingChild" || input == "completeCompany") {
		want = "dependencies"
	}
	if (s.cut && input == "attemptProject") || (s.companyCut && input == "oldCompletedChild") {
		want = "unconfirmed"
		if !s.workspaceDone {
			want = "dependencies"
		} else if s.graph {
			want = "media"
		}
	}
	if effect.pending != want {
		return "ownPendingReason"
	}
	if n.generationDue != (s.generationDue || (s.graph && input == "generationDeadline")) {
		return "immutableDeadline"
	}
	return projectCheck(s.removalProject, input, n.removalProject, effect.debit)
}
