package httpx

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zeromicro/go-zero/rest/pathvar"

	"dragz-admin/backend/internal/pkg/ctxkey"
	apierrors "dragz-admin/backend/internal/pkg/errors"
)

func decodeBody(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body %q: %v", rec.Body.String(), err)
	}
	return body
}

func TestOKWritesEnvelope(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	rec := httptest.NewRecorder()
	OK(rec, req, map[string]any{"id": 1})

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := decodeBody(t, rec)
	if body["code"].(float64) != float64(apierrors.CodeOK) {
		t.Fatalf("code = %v, want %d", body["code"], apierrors.CodeOK)
	}
	// No translator on the request: the message key is returned verbatim.
	if body["message"] != "common.ok" {
		t.Fatalf("message = %v, want common.ok", body["message"])
	}
	data, ok := body["data"].(map[string]any)
	if !ok || data["id"].(float64) != 1 {
		t.Fatalf("data = %v", body["data"])
	}
}

func TestFailOmitsEmptyData(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	rec := httptest.NewRecorder()
	Fail(rec, req, http.StatusNotFound, 40401, "errors.not_found")

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	body := decodeBody(t, rec)
	if _, has := body["data"]; has {
		t.Fatalf("empty data must be omitted, got %v", body["data"])
	}
	if body["message"] != "errors.not_found" {
		t.Fatalf("message = %v", body["message"])
	}
}

func TestFailDataCarriesPayload(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	rec := httptest.NewRecorder()
	FailData(rec, req, http.StatusConflict, 40901, "errors.conflict", map[string]any{"reason": "taken"})

	body := decodeBody(t, rec)
	data, ok := body["data"].(map[string]any)
	if !ok || data["reason"] != "taken" {
		t.Fatalf("data = %v", body["data"])
	}
}

func TestFailHTTPHidesSubjectKey(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/x", nil)
	rec := httptest.NewRecorder()
	FailHTTP(rec, req, apierrors.HTTPError{
		Status:  http.StatusConflict,
		Code:    40901,
		Message: "errors.conflict",
		Data: map[string]any{
			"SubjectKey": "fields.username",
			"Subject":    "stale",
		},
	})

	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409", rec.Code)
	}
	body := decodeBody(t, rec)
	if body["message"] != "errors.conflict" {
		t.Fatalf("message = %v", body["message"])
	}
	// SubjectKey/Subject are message-template inputs, never response payload.
	raw := rec.Body.String()
	if strings.Contains(raw, "SubjectKey") || strings.Contains(raw, "fields.username") {
		t.Fatalf("subject internals leaked into response: %s", raw)
	}
}

func TestDecodeRejectsMalformedJSON(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/x", strings.NewReader("{bad"))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	var payload map[string]any
	if Decode(rec, req, &payload) {
		t.Fatal("Decode returned true for malformed JSON")
	}
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestDecodeAcceptsJSON(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(`{"name":"demo"}`))
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	rec := httptest.NewRecorder()
	var payload struct {
		Name string `json:"name"`
	}
	if !Decode(rec, req, &payload) {
		t.Fatalf("Decode failed: %s", rec.Body.String())
	}
	if payload.Name != "demo" {
		t.Fatalf("name = %q", payload.Name)
	}
}

func TestCurrentUserIDAcceptsAllClaimShapes(t *testing.T) {
	cases := []struct {
		name  string
		value any
		want  uint64
		ok    bool
	}{
		{"float64", float64(7), 7, true},
		{"int64", int64(7), 7, true},
		{"uint64", uint64(7), 7, true},
		{"string", "7", 7, true},
		{"zero", uint64(0), 0, false},
		{"garbage", "abc", 0, false},
		{"missing", nil, 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			if tc.value != nil {
				ctx = context.WithValue(ctx, ctxkey.UserID, tc.value)
			}
			got, ok := CurrentUserID(ctx)
			if got != tc.want || ok != tc.ok {
				t.Fatalf("CurrentUserID = (%d, %v), want (%d, %v)", got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestPathIDAndQueryInt(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req = pathvar.WithVars(req, map[string]string{"id": "42"})
	if id, ok := PathID(req); !ok || id != 42 {
		t.Fatalf("PathID = (%d, %v), want (42, true)", id, ok)
	}
	req = pathvar.WithVars(req, map[string]string{"id": "0"})
	if _, ok := PathID(req); ok {
		t.Fatal("PathID accepted zero")
	}

	if got := QueryInt("3", 10); got != 3 {
		t.Fatalf("QueryInt(3) = %d", got)
	}
	for _, raw := range []string{"", "0", "-1", "abc"} {
		if got := QueryInt(raw, 10); got != 10 {
			t.Fatalf("QueryInt(%q) = %d, want fallback 10", raw, got)
		}
	}
}
