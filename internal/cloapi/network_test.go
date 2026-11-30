package cloapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestListNetworks(t *testing.T) {
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"count":2,"result":[
			{"id":"n-1","subnet_address":"10.0.0.0/24","gateway":"10.0.0.1","mode":"L3","status":"ACTIVE",
			 "external":false,"is_private":true,"ddos_protection":false},
			{"id":"n-2","subnet_address":"192.168.0.0/24","gateway":"192.168.0.1","mode":"L2","status":"BUILD",
			 "external":true,"is_private":true,"ddos_protection":true}]}`))
	}))
	defer srv.Close()

	cli, err := New("token", srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	got, err := cli.ListNetworks(context.Background(), "p-1")
	if err != nil {
		t.Fatal(err)
	}
	if path != "/v2/projects/p-1/networks" {
		t.Fatalf("path = %s", path)
	}
	want := []Network{
		{ID: "n-1", SubnetAddress: "10.0.0.0/24", Gateway: "10.0.0.1", Mode: "L3", Status: "ACTIVE"},
		{ID: "n-2", SubnetAddress: "192.168.0.0/24", Gateway: "192.168.0.1", Mode: "L2", Status: "BUILD", External: true, DdosProtection: true},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d networks, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("network %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}
