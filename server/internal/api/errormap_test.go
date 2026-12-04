package api

import (
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"transcoder/server/internal/services/apikey"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
)

// The console's /api and the public /v1 classify service errors in one
// place (package apierr), so the same failure answers the same status and
// code on both. Each case is a request that fails in the service, sent to
// both routes.
func TestAPIAndV1MapErrorsAlike(t *testing.T) {
	app, router, haveRedis := envelopeApp(t)
	if !haveRedis {
		t.Skip("TEST_REDIS_URL not set: /api needs a session")
	}
	cookie := register(t, app)
	_, key, err := router.keys.Create(t.Context(), uuid.New(), apikey.CreateInput{Name: "errors", Scopes: apikey.AllScopes})
	if err != nil {
		t.Fatal(err)
	}
	missing := uuid.NewString()

	type request struct{ method, path, body string }
	cases := []struct {
		name   string
		api    request
		v1     request
		status int
		code   string
	}{
		{"unknown status filter",
			request{"GET", "/api/tasks?status=bogus", ""}, request{"GET", "/v1/tasks?status=bogus", ""},
			400, "error.param.invalid"},
		{"no items",
			request{"POST", "/api/tasks", `{"options":{"format":"webp"}}`}, request{"POST", "/v1/tasks", `{"options":{"format":"webp"}}`},
			400, "error.param.required"},
		{"invalid url item",
			request{"POST", "/api/tasks", `{"items":[{"url":"ftp://x/a.jpg"}],"options":{"format":"webp"}}`},
			request{"POST", "/v1/tasks", `{"items":[{"url":"ftp://x/a.jpg"}],"options":{"format":"webp"}}`},
			400, "error.param.invalid"},
		{"invalid options",
			request{"POST", "/api/tasks", `{"items":[{"url":"https://x/a.jpg"}],"options":{"format":"bmp"}}`},
			request{"POST", "/v1/tasks", `{"items":[{"url":"https://x/a.jpg"}],"options":{"format":"bmp"}}`},
			400, "error.param.invalid"},
		{"workflow not found",
			request{"POST", "/api/tasks", `{"items":[{"url":"https://x/a.jpg"}],"workflow_id":"` + missing + `"}`},
			request{"POST", "/v1/tasks", `{"items":[{"url":"https://x/a.jpg"}],"workflow_id":"` + missing + `"}`},
			400, "error.param.invalid"},
		{"task not found",
			request{"GET", "/api/tasks/" + missing, ""}, request{"GET", "/v1/tasks/" + missing, ""},
			404, "error.task.not_found"},
		{"cancel missing task",
			request{"POST", "/api/tasks/" + missing + "/cancel", ""}, request{"POST", "/v1/tasks/" + missing + "/cancel", ""},
			404, "error.task.not_found"},
		{"retry missing task",
			request{"POST", "/api/tasks/" + missing + "/retry", ""}, request{"POST", "/v1/tasks/" + missing + "/retry", ""},
			404, "error.task.not_found"},
		{"delete missing task",
			request{"DELETE", "/api/tasks/" + missing, ""}, request{"DELETE", "/v1/tasks/" + missing, ""},
			404, "error.task.not_found"},
		{"delete missing file",
			request{"DELETE", "/api/files/" + missing, ""}, request{"DELETE", "/v1/files/" + missing, ""},
			404, "error.file.not_found"},
		{"upload without filename",
			request{"POST", "/api/upload/init", `{"size":10}`}, request{"POST", "/v1/uploads", `{"size":10}`},
			400, "error.param.required"},
		{"upload size not positive",
			request{"POST", "/api/upload/init", `{"filename":"a.jpg","size":0}`}, request{"POST", "/v1/uploads", `{"filename":"a.jpg","size":0}`},
			400, "error.param.invalid"},
		{"upload size too large",
			request{"POST", "/api/upload/init", `{"filename":"a.jpg","size":1099511627776}`},
			request{"POST", "/v1/uploads", `{"filename":"a.jpg","size":1099511627776}`},
			400, "error.param.invalid"},
		{"upload bad hash",
			request{"POST", "/api/upload/init", `{"filename":"a.jpg","size":10,"hash":"zz"}`},
			request{"POST", "/v1/uploads", `{"filename":"a.jpg","size":10,"sha256":"zz"}`},
			400, "error.param.invalid"},
		{"complete missing upload",
			request{"POST", "/api/upload/complete", `{"key":"uploads/` + missing + `/a.jpg"}`},
			request{"POST", "/v1/uploads/" + missing + "/complete", ""},
			404, "error.file.not_found"},
		{"invalid usage month",
			request{"GET", "/api/usage?month=2026-13", ""}, request{"GET", "/v1/usage?month=2026-13", ""},
			400, "error.param.invalid"},
	}

	send := func(r request, headers map[string]string) (int, string, string) {
		t.Helper()
		var body io.Reader
		if r.body != "" {
			body = strings.NewReader(r.body)
		}
		req := httptest.NewRequest(r.method, r.path, body)
		req.Header.Set(fiber.HeaderContentType, fiber.MIMEApplicationJSON)
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		res := do(t, app, req)
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		var env struct {
			Code string `json:"code"`
		}
		_ = json.Unmarshal(raw, &env)
		return res.StatusCode, env.Code, string(raw)
	}
	console := map[string]string{fiber.HeaderCookie: cookie, fiber.HeaderOrigin: testOrigin}
	public := map[string]string{fiber.HeaderAuthorization: "Bearer " + key}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			as, ac, araw := send(tc.api, console)
			vs, vc, vraw := send(tc.v1, public)
			if as != vs || ac != vc {
				t.Errorf("/api %d %s, /v1 %d %s\n/api: %.300s\n/v1: %.300s", as, ac, vs, vc, araw, vraw)
			}
			if as != tc.status || ac != tc.code {
				t.Errorf("/api %d %s, want %d %s: %.300s", as, ac, tc.status, tc.code, araw)
			}
		})
	}
}
