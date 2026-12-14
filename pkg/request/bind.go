package request

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"

	"lms-cn-api/pkg/apperror"
	"lms-cn-api/pkg/recordid"

	"github.com/gin-gonic/gin"
)

const maxJSONBodyBytes = 4 << 20

func BindJSON(c *gin.Context, target any) error {
	if c.Request.ContentLength > maxJSONBodyBytes {
		return requestBodyTooLarge()
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxJSONBodyBytes)
	if err := c.ShouldBindJSON(target); err != nil {
		if isRequestBodyTooLarge(err) {
			return requestBodyTooLarge()
		}
		return apperror.New(http.StatusUnprocessableEntity, "VALIDATION_FAILED", "Data yang dikirim belum valid")
	}
	normalizeRequestIDs(reflect.ValueOf(target))
	// Drain after decoding so chunked requests with a valid JSON value followed
	// by a large body are subject to the same limit as Content-Length requests.
	if _, err := io.Copy(io.Discard, c.Request.Body); err != nil {
		if isRequestBodyTooLarge(err) {
			return requestBodyTooLarge()
		}
		return apperror.New(http.StatusUnprocessableEntity, "VALIDATION_FAILED", "Data yang dikirim belum valid")
	}
	return nil
}

func isRequestBodyTooLarge(err error) bool {
	var maxBytesError *http.MaxBytesError
	return errors.As(err, &maxBytesError)
}

func requestBodyTooLarge() error {
	return apperror.New(http.StatusRequestEntityTooLarge, "REQUEST_BODY_TOO_LARGE", "Ukuran data yang dikirim melebihi batas")
}

func RequireID(c *gin.Context, name string) (string, error) {
	value := c.Param(name)
	if value == "" {
		return "", apperror.New(http.StatusBadRequest, "INVALID_RESOURCE_ID", "ID resource tidak valid")
	}
	compact, err := recordid.Normalize(value)
	if err != nil {
		return "", apperror.New(http.StatusBadRequest, "INVALID_RESOURCE_ID", "ID resource tidak valid")
	}
	return compact, nil
}

// NormalizeRecordIDQuery accepts legacy UUIDs and compact IDs on query filters
// whose names explicitly identify record IDs. Opaque session and credential
// parameters are excluded.
func NormalizeRecordIDQuery() gin.HandlerFunc {
	return func(c *gin.Context) {
		query := c.Request.URL.Query()
		changed := false
		for key, values := range query {
			if !isRecordIDField(key) {
				continue
			}
			for index, value := range values {
				if compact, err := recordid.Normalize(value); err == nil && compact != value {
					values[index] = compact
					changed = true
				}
			}
			query[key] = values
		}
		if changed {
			c.Request.URL.RawQuery = query.Encode()
		}
		c.Next()
	}
}

func normalizeRequestIDs(value reflect.Value) {
	if !value.IsValid() {
		return
	}
	if value.Kind() == reflect.Pointer {
		if !value.IsNil() {
			normalizeRequestIDs(value.Elem())
		}
		return
	}
	if value.Type() == reflect.TypeOf(json.RawMessage{}) {
		return
	}
	switch value.Kind() {
	case reflect.Struct:
		for index := 0; index < value.NumField(); index++ {
			field := value.Field(index)
			if !field.CanSet() {
				continue
			}
			name := strings.Split(value.Type().Field(index).Tag.Get("json"), ",")[0]
			if name == "" || name == "-" {
				continue
			}
			if isRecordIDField(name) {
				normalizeIDValue(field)
				continue
			}
			normalizeRequestIDs(field)
		}
	case reflect.Slice, reflect.Array:
		for index := 0; index < value.Len(); index++ {
			normalizeRequestIDs(value.Index(index))
		}
	}
}

func normalizeIDValue(value reflect.Value) {
	if value.Kind() == reflect.Pointer {
		if !value.IsNil() {
			normalizeIDValue(value.Elem())
		}
		return
	}
	switch value.Kind() {
	case reflect.String:
		if compact, err := recordid.Normalize(value.String()); err == nil {
			value.SetString(compact)
		}
	case reflect.Slice, reflect.Array:
		for index := 0; index < value.Len(); index++ {
			normalizeIDValue(value.Index(index))
		}
	}
}

func isRecordIDField(name string) bool {
	name = strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(name, "_", ""), "-", ""))
	switch name {
	case "id", "sessionid", "requestid", "receipt", "receiptid", "submissionreceipt", "idempotencykey", "startidempotencykey", "criterionid":
		return false
	}
	known := map[string]struct{}{
		"userid": {}, "userids": {}, "expecteduserids": {}, "adduserids": {}, "removeuserids": {},
		"academicyearid": {}, "classgroupid": {}, "homeroomteacherid": {}, "subjectid": {},
		"courseid": {}, "teacherid": {}, "studentid": {}, "studentids": {}, "questionid": {},
		"sourcequestionid": {}, "optionid": {}, "sourceoptionid": {}, "examid": {},
		"examquestionid": {}, "selectedoptionid": {}, "attemptid": {}, "answerid": {},
		"actorid": {}, "entityid": {}, "materialid": {}, "attachmentid": {},
		"assignmentid": {}, "submissionid": {}, "gradedby": {}, "authorid": {},
		"quizid": {}, "slotid": {}, "planid": {}, "overrideid": {}, "substituteteacherid": {},
		"createdby": {}, "updatedby": {}, "assigneeid": {}, "requesterid": {}, "reviewerid": {},
		"participantids": {},
	}
	_, ok := known[name]
	return ok
}
