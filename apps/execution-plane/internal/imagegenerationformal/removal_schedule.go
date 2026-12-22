package imagegenerationformal

const (
	leasedWorkspace = iota
	firstProject
	secondProject
	companyRetry
)

type removalSchedule struct {
	ageKey                           [4]int
	attempts                         [4]int
	rounds                           int
	claimedWorkspace, claimedCompany bool
}

var scheduleRoot = removalSchedule{ageKey: [4]int{-1, 0, 0, 1}, attempts: [4]int{1, 0, 0, 1}}
var scheduleInputs = []string{"pollFresh", "pollStale"}

func scheduleStep(s removalSchedule, input string) (removalSchedule, int) {
	return s.poll(input, s.ageKey)
}

func (s removalSchedule) poll(input string, priority [4]int) (removalSchedule, int) {
	if s.claimedCompany {
		return s, -1
	}
	slot := companyRetry
	for candidate := secondProject; candidate >= leasedWorkspace; candidate-- {
		if candidate == leasedWorkspace && (input == "pollFresh" || s.claimedWorkspace) {
			continue
		}
		if priority[candidate] <= priority[slot] {
			slot = candidate
		}
	}
	s.rounds++
	s.attempts[slot]++
	s.ageKey[slot] = 1 + s.rounds
	s.claimedWorkspace = s.claimedWorkspace || slot == leasedWorkspace
	s.claimedCompany = slot == companyRetry
	return s, slot
}

func scheduleCheck(s removalSchedule, input string, n removalSchedule, slot int) string {
	if s.claimedCompany {
		return ""
	}
	if (slot == leasedWorkspace) != (input == "pollStale" && !s.claimedWorkspace) {
		return "workspaceLeaseEligibility"
	}
	if n.rounds != s.rounds+1 || n.claimedCompany != (slot == companyRetry) {
		return "oneClaimPerPoll"
	}
	if !n.claimedCompany && (n.rounds >= 4 || n.rounds >= 3 && !n.claimedWorkspace) {
		return "boundedRetryRotation"
	}
	return ""
}
