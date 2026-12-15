package practice

import (
	"strings"
	"testing"
)

func TestQuizListSelectBindsEveryStudentAggregate(t *testing.T) {
	args := quizListSelectArgs("synthetic-student")
	if placeholders := strings.Count(quizListSelect, "?"); placeholders != len(args) {
		t.Fatalf("quiz list query has %d placeholders but %d arguments", placeholders, len(args))
	}
	for _, arg := range args {
		if arg != "synthetic-student" {
			t.Fatalf("quiz list aggregate should be scoped to the requested student, got %#v", args)
		}
	}
}
