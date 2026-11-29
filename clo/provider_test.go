package clo

import (
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

var (
	authKey   string
	baseUrl   string
	projectID string
)

var (
	testAccProvider  *schema.Provider
	testAccProviders map[string]func() (*schema.Provider, error)
)

func init() {
	testAccProvider = Provider()
	testAccProviders = map[string]func() (*schema.Provider, error){
		"clo": func() (*schema.Provider, error) {
			return testAccProvider, nil
		},
	}
	projectID = os.Getenv("CLO_API_PROJECT_ID")
	authKey = os.Getenv("CLO_API_AUTH_TOKEN")
	baseUrl = os.Getenv("CLO_API_AUTH_URL")
}

// skipIfNotAcc skips a test before it makes any real API calls unless acceptance
// testing is enabled. resource.Test() already gates on TF_ACC, but tests that build
// fixtures (servers, volumes, …) before calling it need this guard too, so plain
// `go test ./...` stays green without credentials.
func skipIfNotAcc(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test skipped; set TF_ACC=1 (and the CLO_API_* env) to run")
	}
}

func testAccCloPreCheck(t *testing.T) {
	if _, b := os.LookupEnv("CLO_API_PROJECT_ID"); !b {
		t.Fatal("CLO_API_PROJECT_ID env should be provided")
	}
	if _, b := os.LookupEnv("CLO_API_AUTH_URL"); !b {
		t.Fatal("CLO_API_AUTH_URL env should be provided")
	}
	if _, b := os.LookupEnv("CLO_API_AUTH_TOKEN"); !b {
		t.Fatal("CLO_API_AUTH_TOKEN env should be provided")
	}
}

// TestProvider_projectIDForceNew guards against a resource silently ignoring a
// project_id change: the API has no way to move an object between projects, so
// any resource that takes a configurable project_id must be recreated instead.
func TestProvider_projectIDForceNew(t *testing.T) {
	for name, r := range Provider().ResourcesMap {
		s, ok := r.Schema["project_id"]
		if !ok || s.Computed && !s.Optional && !s.Required {
			continue
		}
		if !s.ForceNew {
			t.Errorf("%s: project_id must be ForceNew", name)
		}
	}
}
