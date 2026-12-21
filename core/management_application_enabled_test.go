package core

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestApplicationToggleKeepsManagementAndHidesSessions(t *testing.T) {
	engine := NewEngine("fixture", &stubAgent{}, nil, "", LangEnglish)
	management := NewManagementServer(0, "fixture-token", nil)
	management.RegisterEngine("fixture", engine)
	var saved []bool
	var saveError error
	management.SetSaveProjectSettings(func(name string, change ProjectSettingsUpdate) error {
		if name != "fixture" || change.ApplicationEnabled == nil {
			t.Fatalf("unexpected settings write for %s", name)
		}
		if saveError != nil {
			return saveError
		}
		saved = append(saved, *change.ApplicationEnabled)
		return nil
	})
	handler := management.buildHandler(http.NewServeMux())
	call := func(method, path, body string, authenticated bool, status int) string {
		t.Helper()
		request := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
		if authenticated {
			request.Header.Set("Authorization", "Bearer fixture-token")
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != status {
			t.Fatalf("%s %s returned %d: %s", method, path, response.Code, response.Body.String())
		}
		return response.Body.String()
	}
	const toggle = "/projects/fixture/application-enabled"
	const disable = `{"enabled":false}`
	call(http.MethodPut, toggle, disable, false, http.StatusUnauthorized)
	call(http.MethodPut, toggle, `{"enabled":null}`, true, http.StatusBadRequest)
	saveError = errors.New("configuration is unavailable")
	call(http.MethodPut, toggle, disable, true, http.StatusInternalServerError)
	if !engine.ApplicationEnabled() {
		t.Fatal("the application was disabled despite a failed config write")
	}
	saveError = nil
	call(http.MethodPut, toggle, disable, true, http.StatusOK)
	listed := func(path string) []struct {
		Enabled bool `json:"application_enabled"`
	} { t.Helper(); var response struct {
		Data struct {
			Projects []struct {
				Enabled bool `json:"application_enabled"`
			} `json:"projects"`
		} `json:"data"`
	}; if err := json.Unmarshal([]byte(call(http.MethodGet, path, "", true, http.StatusOK)), &response); err != nil {
		t.Fatal(err)
	}; return response.Data.Projects }
	if items := listed("/projects"); len(items) != 0 {
		t.Fatal("disabled application remained in the session picker")
	}
	if items := listed("/projects?include_disabled=1"); len(items) != 1 || items[0].Enabled {
		t.Fatal("management must retain the disabled application and its status")
	}
	call(http.MethodGet, "/projects/fixture/sessions", "", true, http.StatusConflict)
	call(http.MethodGet, "/projects/fixture/external-sessions", "", true, http.StatusConflict)
	call(http.MethodPut, toggle, `{"enabled":true}`, true, http.StatusOK)
	call(http.MethodGet, "/projects/fixture/sessions", "", true, http.StatusOK)
	if items := listed("/projects"); len(items) != 1 || !items[0].Enabled || len(saved) != 2 || saved[0] || !saved[1] {
		t.Fatal("enable did not restore the configured application")
	}
}
