package core

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type recentTestAgent struct {
	externalSessionTestAgent
	calls int
}

func (a *recentTestAgent) ListExternalSessions(_ context.Context, cursor string) (ExternalSessionPage, error) {
	a.calls++
	if cursor == "" {
		var rows []ExternalSession
		for i := 0; i < 8; i++ {
			rows = append(rows, ExternalSession{ID: fmt.Sprint(i), Name: strings.Repeat("中文会话", 30), Busy: i != 0, UpdatedAt: int64(20 - i)})
		}
		return ExternalSessionPage{Sessions: rows, NextCursor: "next"}, nil
	}
	return ExternalSessionPage{Sessions: []ExternalSession{{ID: "old-busy", Busy: true, UpdatedAt: 1}, {ID: "7", Busy: true, UpdatedAt: 13}}}, nil
}

func TestManagementRecentSessionsPagesAndCompression(t *testing.T) {
	m, _, engine := testManagementServer(t, "tok")
	agent := &recentTestAgent{}
	engine.agent = agent
	handler := m.buildHandler(http.NewServeMux())

	read := func(cursor, accept string, wantCode int, compressed bool) recentSessionPage {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/api/v1/recent-sessions"+cursor, nil)
		r.Header.Set("Authorization", "Bearer tok")
		r.Header.Set("Accept-Encoding", accept)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != wantCode {
			t.Fatalf("status = %d, body %s", w.Code, w.Body)
		}
		if wantCode != http.StatusOK {
			return recentSessionPage{}
		}
		if got := w.Header().Get("Content-Encoding"); (got == "gzip") != compressed || w.Header().Get("Vary") != "Accept-Encoding" {
			t.Fatalf("unexpected response headers: %v", w.Header())
		}
		decoder := json.NewDecoder(w.Body)
		if compressed {
			reader, err := gzip.NewReader(w.Body)
			if err != nil {
				t.Fatal(err)
			}
			defer reader.Close()
			decoder = json.NewDecoder(reader)
		}
		var reply struct {
			OK   bool
			Data recentSessionPage
		}
		if err := decoder.Decode(&reply); err != nil || !reply.OK {
			t.Fatalf("decode failed: %v", err)
		}
		return reply.Data
	}

	first := read("", "gzip", http.StatusOK, true)
	plain := read("", "gzip;q=0, br", http.StatusOK, false)
	if len(first.Sessions) != 6 || first.NextCursor == "" || first.NextCursor != plain.NextCursor {
		t.Fatalf("unexpected first page: %#v", first)
	}
	for _, row := range first.Sessions {
		if !row.Busy {
			t.Fatalf("idle session preceded a running session: %#v", row)
		}
	}
	second := read("?cursor="+first.NextCursor, "", http.StatusOK, false)
	if len(second.Sessions) != 3 || second.Sessions[1].ID != "old-busy" ||
		second.Sessions[2].Busy || second.NextCursor != "" || agent.calls != 2 {
		t.Fatalf("unexpected second page or source refresh: %#v, %d calls", second, agent.calls)
	}
	read("?cursor=expired.6", "", http.StatusGone, false)
}
