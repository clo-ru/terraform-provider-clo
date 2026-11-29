package cloapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	gen "github.com/clo-ru/cloapi-go-client/v3"
)

func TestProjectFromSchema(t *testing.T) {
	created := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	got := projectFromSchema(&gen.ProjectDetailSchema{
		Id:             "p-1",
		Name:           "project-123",
		DisplayName:    strptr("prod"),
		Description:    strptr("main"),
		Status:         "STOPPED",
		SwitchStatus:   "OFF",
		StoppingReason: strptr("USER"),
		HasAbuse:       boolptr(true),
		Created:        created,
	})
	want := Project{
		ID: "p-1", Name: "project-123", DisplayName: "prod", Description: "main",
		Status: "STOPPED", SwitchStatus: "OFF", StoppingReason: "USER", HasAbuse: true,
		CreatedIn: "2026-01-02T03:04:05Z",
	}
	if got != want {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}

	if got := projectFromSchema(&gen.ProjectDetailSchema{Id: "p-2"}); got.DisplayName != "" || got.HasAbuse {
		t.Fatalf("nil optionals should map to zero values, got %+v", got)
	}
}

func TestPatchProjectLimits(t *testing.T) {
	var method, path string
	var body map[string]interface{}
	status := http.StatusAccepted
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		b, _ := io.ReadAll(r.Body)
		body = nil
		_ = json.Unmarshal(b, &body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if status >= 400 {
			_, _ = w.Write([]byte(`{"code":400,"message":"limit servers must be greater than used"}`))
		}
	}))
	defer srv.Close()

	cli, err := New("token", srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	five := 5

	t.Run("sets and removes limits", func(t *testing.T) {
		err := cli.PatchProjectLimits(context.Background(), "p-1", map[string]*int{"servers": &five, "disk-space": nil})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if method != http.MethodPatch || path != "/v2/projects/p-1/limits" {
			t.Fatalf("request = %s %s", method, path)
		}
		if v, ok := body["servers"]; !ok || v != float64(5) {
			t.Fatalf("servers = %v (present %v), want 5", v, ok)
		}
		// The point of building the body by hand: removal must be an explicit null.
		if v, ok := body["disk-space"]; !ok || v != nil {
			t.Fatalf("disk-space = %v (present %v), want explicit null", v, ok)
		}
	})

	t.Run("no limits makes no request", func(t *testing.T) {
		method = ""
		if err := cli.PatchProjectLimits(context.Background(), "p-1", nil); err != nil {
			t.Fatal(err)
		}
		if method != "" {
			t.Fatalf("expected no request, got %s", method)
		}
	})

	t.Run("API error is returned", func(t *testing.T) {
		status = http.StatusBadRequest
		err := cli.PatchProjectLimits(context.Background(), "p-1", map[string]*int{"servers": &five})
		if err == nil {
			t.Fatal("expected error")
		}
		if !gen.IsClientError(err) {
			t.Fatalf("expected an API client error, got %T: %v", err, err)
		}
	})
}
