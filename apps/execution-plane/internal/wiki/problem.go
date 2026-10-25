package wiki

import (
	"errors"
	"strings"
	"unicode/utf8"
)

const ReportedProblemCode = "managed_inbox_reported_problem"
const MaxReportedProblemRunes = 2000

var errInvalidReportedProblem = errors.New("wiki: invalid reported problem")
var errReportedProblemNotApplicable = errors.New("wiki: reported problem is not applicable")

type ReportedProblem struct {
	Message string
}

func NewReportedProblem(message string) (*ReportedProblem, error) {
	if !utf8.ValidString(message) || strings.TrimSpace(message) == "" || strings.ContainsRune(message, '\x00') || utf8.RuneCountInString(message) > MaxReportedProblemRunes {
		return nil, errInvalidReportedProblem
	}

	return &ReportedProblem{Message: message}, nil
}

func (p *ReportedProblem) Error() string {
	return ReportedProblemCode
}
