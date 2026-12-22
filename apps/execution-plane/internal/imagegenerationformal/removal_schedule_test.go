package imagegenerationformal

import "testing"

func TestRemovalScheduleFixedPoint(t *testing.T) {
	fixedPoint(t, explore(scheduleRoot, scheduleInputs, scheduleStep, scheduleCheck), 13, 2, 4)
}

func TestRemovalScheduleCounterexample(t *testing.T) {
	attemptsThenKindAndCreation := func(s removalSchedule, input string) (removalSchedule, int) {
		return s.poll(input, s.attempts)
	}
	removalTrace(t, explore(scheduleRoot, []string{"pollFresh"}, attemptsThenKindAndCreation, scheduleCheck), "boundedRetryRotation")
	ignoreLease := func(s removalSchedule, input string) (removalSchedule, int) {
		return scheduleStep(s, "pollStale")
	}
	removalTrace(t, explore(scheduleRoot, scheduleInputs, ignoreLease, scheduleCheck), "workspaceLeaseEligibility")
	missClaim := func(s removalSchedule, input string) (removalSchedule, int) {
		return s, -1
	}
	removalTrace(t, explore(scheduleRoot, scheduleInputs, missClaim, scheduleCheck), "oneClaimPerPoll")
}
