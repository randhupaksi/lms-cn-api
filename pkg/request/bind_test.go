package request

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"lms-cn-api/pkg/recordid"

	"github.com/gin-gonic/gin"
)

func TestNormalizeRequestIDsKeepsOpaqueValues(t *testing.T) {
	legacy := "00000000-0000-4000-8000-000000000363"
	compact, err := recordid.FromUUID(legacy)
	if err != nil {
		t.Fatal(err)
	}
	request := struct {
		CourseID  string   `json:"course_id"`
		UserIDs   []string `json:"user_ids"`
		SessionID string   `json:"session_id"`
		Receipt   string   `json:"receipt"`
		ID        string   `json:"id"`
	}{CourseID: legacy, UserIDs: []string{legacy}, SessionID: legacy, Receipt: legacy, ID: legacy}

	normalizeRequestIDs(reflect.ValueOf(&request))
	if request.CourseID != compact || !reflect.DeepEqual(request.UserIDs, []string{compact}) {
		t.Fatalf("record references were not normalized: %#v", request)
	}
	if request.SessionID != legacy || request.Receipt != legacy || request.ID != legacy {
		t.Fatalf("opaque identifiers were changed: %#v", request)
	}
}

func TestRequireIDAcceptsLegacyUUIDAndReturnsCompactValue(t *testing.T) {
	gin.SetMode(gin.TestMode)
	legacy := "00000000-0000-4000-8000-000000000363"
	want, err := recordid.FromUUID(legacy)
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	router.GET("/:recordID", func(c *gin.Context) {
		value, err := RequireID(c, "recordID")
		if err != nil {
			c.Status(http.StatusBadRequest)
			return
		}
		c.String(http.StatusOK, value)
	})
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/"+legacy, nil))
	if recorder.Code != http.StatusOK || recorder.Body.String() != want {
		t.Fatalf("legacy route ID response = (%d, %q), want (%d, %q)", recorder.Code, recorder.Body.String(), http.StatusOK, want)
	}
}

func TestRecordIDFieldNamesAreScoped(t *testing.T) {
	for name, want := range map[string]bool{
		"course_id": true, "classGroupID": true, "submission_receipt": false,
		"session_id": false, "idempotency_key": false, "criterion_id": false,
		"request_id": false, "user_ids": true,
	} {
		if got := isRecordIDField(name); got != want {
			t.Errorf("isRecordIDField(%q) = %t, want %t", name, got, want)
		}
	}
}
