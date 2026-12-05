package assignments

import (
	"encoding/json"
	"testing"

	"lms-cn-api/pkg/apperror"
)

func TestGradeRequestScorePresenceAndZero(t *testing.T) {
	tests := []struct {
		name            string
		payload         string
		wantScore       float64
		wantCode        string
		wantDecodeError bool
	}{
		{name: "score omitted", payload: `{}`, wantCode: "ASSIGNMENT_SCORE_REQUIRED"},
		{name: "score null", payload: `{"score":null}`, wantCode: "ASSIGNMENT_SCORE_REQUIRED"},
		{name: "empty score string", payload: `{"score":""}`, wantDecodeError: true},
		{name: "explicit zero", payload: `{"score":0}`, wantScore: 0},
		{name: "valid positive score", payload: `{"score":7.5}`, wantScore: 7.5},
		{name: "negative score", payload: `{"score":-1}`, wantCode: "ASSIGNMENT_SCORE_INVALID"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var request GradeRequest
			if err := json.Unmarshal([]byte(test.payload), &request); err != nil {
				if test.wantDecodeError {
					return
				}
				t.Fatalf("unmarshal request: %v", err)
			}
			if test.wantDecodeError {
				t.Fatal("empty score string should be rejected during request decoding")
			}

			got, err := validateGradeScore(request.Score)
			if test.wantCode != "" {
				appErr, ok := apperror.As(err)
				if !ok || appErr.Code != test.wantCode {
					t.Fatalf("validateGradeScore() error = %v, want code %q", err, test.wantCode)
				}
				return
			}
			if err != nil {
				t.Fatalf("validateGradeScore() error = %v", err)
			}
			if got != test.wantScore {
				t.Fatalf("validateGradeScore() = %v, want %v", got, test.wantScore)
			}
		})
	}
}
