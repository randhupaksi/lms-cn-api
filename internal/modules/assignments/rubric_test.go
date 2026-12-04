package assignments

import (
	"testing"
)

func TestEncodeRubricRequiresPointTotalToMatchAssignment(t *testing.T) {
	criteria := []RubricCriterion{
		{ID: "concept", Title: "Ketepatan konsep", MaxScore: 6},
		{ID: "reasoning", Title: "Penalaran", MaxScore: 4},
	}
	encoded, err := encodeRubric(criteria, 10)
	if err != nil || encoded == nil {
		t.Fatalf("valid rubric rejected: value=%v err=%v", encoded, err)
	}
	if _, err := encodeRubric(criteria, 12); err == nil {
		t.Fatal("rubric total that differs from assignment score must be rejected")
	}
}

func TestValidateRubricScoresRequiresEveryCriterionAndMatchingTotal(t *testing.T) {
	raw := `[{"id":"concept","title":"Konsep","max_score":6},{"id":"reasoning","title":"Penalaran","max_score":4}]`
	scores := []RubricScore{{CriterionID: "concept", Score: 5}, {CriterionID: "reasoning", Score: 3}}
	if _, err := validateRubricScores(&raw, scores, 8); err != nil {
		t.Fatalf("valid criterion scores rejected: %v", err)
	}
	if _, err := validateRubricScores(&raw, scores[:1], 5); err == nil {
		t.Fatal("incomplete rubric must be rejected")
	}
	if _, err := validateRubricScores(&raw, scores, 9); err == nil {
		t.Fatal("total score that differs from criterion sum must be rejected")
	}
	if _, err := validateRubricScores(&raw, []RubricScore{{CriterionID: "unknown", Score: 2}, scores[1]}, 5); err == nil {
		t.Fatal("unknown criterion ID must be rejected")
	}
}
