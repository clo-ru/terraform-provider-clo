package clo

import (
	"context"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/clo-ru/terraform-provider-clo/v2/internal/cloapi"
	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

func TestProvider_internalValidate(t *testing.T) {
	if err := Provider().InternalValidate(); err != nil {
		t.Fatal(err)
	}
}

func TestProject_validation(t *testing.T) {
	cases := []struct {
		name    string
		cfg     map[string]interface{}
		wantErr string
	}{
		{"minimal", map[string]interface{}{"display_name": "prod"}, ""},
		{"40 Cyrillic characters", map[string]interface{}{"display_name": strings.Repeat("ж", 40)}, ""},
		{"empty name", map[string]interface{}{"display_name": ""}, "between 1 and 40"},
		{"41 characters", map[string]interface{}{"display_name": strings.Repeat("a", 41)}, "between 1 and 40"},
		{"long description", map[string]interface{}{"display_name": "p", "description": strings.Repeat("a", 301)}, "between 0 and 300"},
		{"valid limit", map[string]interface{}{"display_name": "p", "limit": []interface{}{
			map[string]interface{}{"name": "disk_space", "max": 0}}}, ""},
		{"unknown limit", map[string]interface{}{"display_name": "p", "limit": []interface{}{
			map[string]interface{}{"name": "volumes", "max": 1}}}, "expected limit.0.name to be one of"},
		{"negative limit", map[string]interface{}{"display_name": "p", "limit": []interface{}{
			map[string]interface{}{"name": "servers", "max": -1}}}, "to be at least (0)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			diags := resourceProject().Validate(terraform.NewResourceConfigRaw(tc.cfg))
			if tc.wantErr == "" {
				if diags.HasError() {
					t.Fatalf("unexpected error: %v", diags)
				}
				return
			}
			var msgs []string
			for _, d := range diags {
				msgs = append(msgs, d.Summary+" "+d.Detail)
			}
			if all := strings.Join(msgs, "; "); !diags.HasError() || !strings.Contains(all, tc.wantErr) {
				t.Fatalf("expected error containing %q, got %q", tc.wantErr, all)
			}
		})
	}
}

func TestProject_descriptionCannotBeCleared(t *testing.T) {
	r := resourceProject()
	state := &terraform.InstanceState{ID: "p-1", Attributes: map[string]string{
		"display_name": "prod", "description": "main", "enabled": "true", "force_destroy": "false",
	}}
	plan := func(cfg map[string]interface{}) error {
		_, err := r.Diff(context.Background(), state, terraform.NewResourceConfigRaw(cfg), nil)
		return err
	}
	if err := plan(map[string]interface{}{"display_name": "prod"}); err == nil || !strings.Contains(err.Error(), "can't be removed") {
		t.Fatalf("removing the description: got %v, want a can't-be-removed error", err)
	}
	if err := plan(map[string]interface{}{"display_name": "prod", "description": "other"}); err != nil {
		t.Fatalf("changing the description should be allowed: %v", err)
	}
}

func TestProject_limitsPatch(t *testing.T) {
	ip := func(i int) *int { return &i }

	got := projectLimitsPatch(
		map[string]int{"servers": 5, "disk_space": 100, "addresses": 2},
		map[string]int{"servers": 5, "disk_space": 200, "dbaas_clusters": 0},
	)
	want := map[string]*int{
		"disk-space":     ip(200), // changed
		"dbaas-clusters": ip(0),   // added; 0 is a real cap, not "unset"
		"addresses":      nil,     // removed -> no per-project cap
		// servers unchanged -> not sent
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("patch = %s, want %s", fmtPatch(got), fmtPatch(want))
	}

	// On create, a default cap the config doesn't list is removed, so the
	// first apply converges.
	current := projectLimitMap(flattenProjectLimits([]cloapi.ProjectLimit{{Name: "disk-space", Max: ip(500)}}))
	got = projectLimitsPatch(current, map[string]int{"servers": 1})
	if !reflect.DeepEqual(got, map[string]*int{"servers": ip(1), "disk-space": nil}) {
		t.Fatalf("create patch = %s", fmtPatch(got))
	}
}

func fmtPatch(p map[string]*int) string {
	var parts []string
	for k, v := range p {
		if v == nil {
			parts = append(parts, k+"=null")
		} else {
			parts = append(parts, fmt.Sprintf("%s=%d", k, *v))
		}
	}
	return "{" + strings.Join(parts, " ") + "}"
}

func TestProject_flattenLimits(t *testing.T) {
	ip := func(i int) *int { return &i }
	got := flattenProjectLimits([]cloapi.ProjectLimit{
		{Name: "servers", Max: ip(5)},
		{Name: "disk-space", Max: ip(0)},   // a real cap of zero
		{Name: "addresses", Max: nil},      // disabled -> no cap, left out
		{Name: "ssh-keypair", Max: ip(10)}, // technical quota users can't set
		{Name: "s3-max-space", Max: ip(1024)},
	})
	want := []interface{}{
		map[string]interface{}{"name": "servers", "max": 5},
		map[string]interface{}{"name": "disk_space", "max": 0},
		map[string]interface{}{"name": "s3_max_space", "max": 1024},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestProject_describeCounts(t *testing.T) {
	got := describeCounts(map[string]int{"server": 2, "address": 3, "volume": 1, "snapshot": 0, "DBaaS cluster": 1})
	want := []string{"1 DBaaS cluster", "1 volume", "2 servers", "3 addresses"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if got := describeCounts(map[string]int{"server": 0}); len(got) != 0 {
		t.Fatalf("empty project should describe as nothing, got %v", got)
	}
}

func TestProject_findByDisplayName(t *testing.T) {
	projects := []cloapi.Project{
		{ID: "old", DisplayName: "prod", Status: deletedProject},
		{ID: "live", DisplayName: "prod", Status: activeProject},
		{ID: "a", DisplayName: "dup", Status: activeProject},
		{ID: "b", DisplayName: "dup", Status: stoppedProject},
	}
	if p, err := findProjectByDisplayName(projects, "prod"); err != nil || p.ID != "live" {
		t.Fatalf("prod: got %v, %v; want the live project, skipping the deleted one", p, err)
	}
	if _, err := findProjectByDisplayName(projects, "dup"); err == nil || !strings.Contains(err.Error(), "more than one") {
		t.Fatalf("dup: got %v, want a more-than-one error", err)
	}
	if _, err := findProjectByDisplayName(projects, "missing"); err == nil || !strings.Contains(err.Error(), "no project named") {
		t.Fatalf("missing: got %v, want a not-found error", err)
	}
}

// Acceptance tests. Each creates a real project, so the account needs a free
// project slot and a non-negative balance.

func testAccProjectName() string {
	return "tf-acc-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
}

// TestAccCloProject_basic walks the full lifecycle: create with a limit,
// rename and re-describe, change and add limits, switch off and on, look up
// via both data sources, import, and destroy an empty project without
// force_destroy.
func TestAccCloProject_basic(t *testing.T) {
	skipIfNotAcc(t)
	name := testAccProjectName()
	addr := "clo_project.test"

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccCloPreCheck(t) },
		ProviderFactories: testAccProviders,
		CheckDestroy:      testAccCheckProjectDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccCloProjectConf(name, "first", true, `limit {
    name = "servers"
    max  = 2
  }`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "display_name", name),
					resource.TestCheckResourceAttr(addr, "description", "first"),
					resource.TestCheckResourceAttr(addr, "status", activeProject),
					resource.TestCheckResourceAttr(addr, "switch_status", switchOnProject),
					resource.TestCheckResourceAttr(addr, "enabled", "true"),
					resource.TestCheckResourceAttr(addr, "limit.#", "1"),
					resource.TestCheckTypeSetElemNestedAttrs(addr, "limit.*", map[string]string{"name": "servers", "max": "2"}),
					resource.TestCheckResourceAttrSet(addr, "name"),
				),
			},
			{
				Config: testAccCloProjectConf(name+"-2", "second", true, `limit {
    name = "servers"
    max  = 3
  }
  limit {
    name = "addresses"
    max  = 0
  }`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "display_name", name+"-2"),
					resource.TestCheckResourceAttr(addr, "description", "second"),
					resource.TestCheckResourceAttr(addr, "limit.#", "2"),
					resource.TestCheckTypeSetElemNestedAttrs(addr, "limit.*", map[string]string{"name": "servers", "max": "3"}),
					resource.TestCheckTypeSetElemNestedAttrs(addr, "limit.*", map[string]string{"name": "addresses", "max": "0"}),
				),
			},
			{
				// Dropping the addresses block removes that cap.
				Config: testAccCloProjectConf(name+"-2", "second", false, `limit {
    name = "servers"
    max  = 3
  }`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "enabled", "false"),
					resource.TestCheckResourceAttr(addr, "status", stoppedProject),
					resource.TestCheckResourceAttr(addr, "switch_status", "OFF"),
					resource.TestCheckResourceAttr(addr, "limit.#", "1"),
				),
			},
			{
				Config: testAccCloProjectConf(name+"-2", "second", true, `limit {
    name = "servers"
    max  = 3
  }`) + `
data "clo_project" "by_name" {
  display_name = clo_project.test.display_name
}

data "clo_project" "by_id" {
  id = clo_project.test.id
}

data "clo_projects" "all" {
  depends_on = [clo_project.test]
}`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "status", activeProject),
					resource.TestCheckResourceAttrPair("data.clo_project.by_name", "id", addr, "id"),
					resource.TestCheckResourceAttrPair("data.clo_project.by_id", "display_name", addr, "display_name"),
					resource.TestCheckResourceAttrPair("data.clo_project.by_id", "description", addr, "description"),
					resource.TestCheckTypeSetElemNestedAttrs("data.clo_projects.all", "result.*", map[string]string{
						"display_name": name + "-2", "description": "second", "switch_status": switchOnProject,
					}),
				),
			},
			{
				ResourceName:      addr,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccCloProject_destroyGuard checks that destroy refuses a non-empty
// project, then that force_destroy deletes it along with its contents. The
// volume is created behind Terraform's back, as the guard is meant to catch.
func TestAccCloProject_destroyGuard(t *testing.T) {
	skipIfNotAcc(t)
	cli, err := getTestClient()
	if err != nil {
		t.Fatalf("get test client: %v", err)
	}
	name := testAccProjectName()
	var projectID string

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccCloPreCheck(t) },
		ProviderFactories: testAccProviders,
		CheckDestroy:      testAccCheckProjectDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccCloProjectGuardConf(name, false),
				Check: func(s *terraform.State) error {
					projectID = s.RootModule().Resources["clo_project.test"].Primary.ID
					_, err := cli.CreateVolume(context.Background(), cloapi.VolumeCreateParams{
						ProjectID: projectID, Name: "guard", Size: 10,
					})
					return err
				},
			},
			{
				Config:      testAccCloProjectGuardConf(name, false),
				Destroy:     true,
				ExpectError: regexp.MustCompile(`still contains 1 volume`),
			},
			{
				// force_destroy changes in place, then the final destroy deletes the project and the volume.
				Config: testAccCloProjectGuardConf(name, true),
				Check:  resource.TestCheckResourceAttr("clo_project.test", "force_destroy", "true"),
			},
		},
	})
}

func testAccCloProjectConf(name, description string, enabled bool, limits string) string {
	return fmt.Sprintf(`
resource "clo_project" "test" {
  display_name = %q
  description  = %q
  enabled      = %t
  %s
}`, name, description, enabled, limits)
}

func testAccCloProjectGuardConf(name string, force bool) string {
	return fmt.Sprintf(`
resource "clo_project" "test" {
  display_name  = %q
  force_destroy = %t
}`, name, force)
}

func testAccCheckProjectDestroy(st *terraform.State) error {
	cli := testAccProvider.Meta().(*providerMeta).v3
	for _, rs := range st.RootModule().Resources {
		if rs.Type != "clo_project" {
			continue
		}
		p, err := cli.GetProject(context.Background(), rs.Primary.ID)
		if cloapi.IsNotFound(err) {
			continue
		}
		if err != nil {
			return err
		}
		return fmt.Errorf("clo project %s still exists (status %s)", rs.Primary.ID, p.Status)
	}
	return nil
}

// TestAccCloProject_privateServer creates a project, picks an image from that
// project's own image list, and creates a server in it with no public IP. With
// no addresses block the API gives the server exactly one internal address.
// Destroying the server and then the project in one run, without
// force_destroy, also checks that the guard doesn't count resources Terraform
// has just deleted.
func TestAccCloProject_privateServer(t *testing.T) {
	skipIfNotAcc(t)
	name := testAccProjectName()
	projectAddr, serverAddr := "clo_project.test", "clo_compute_instance.private"

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccCloPreCheck(t) },
		ProviderFactories: testAccProviders,
		CheckDestroy: func(s *terraform.State) error {
			if err := testAccCheckInstanceDestroy(s); err != nil {
				return err
			}
			return testAccCheckProjectDestroy(s)
		},
		Steps: []resource.TestStep{
			{
				Config: testAccCloProjectPrivateServerConf(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.clo_project_images.test", "project_id", projectAddr, "id"),
					resource.TestCheckResourceAttr(serverAddr, "status", activeInstance),
					resource.TestCheckResourceAttrPair(serverAddr, "project_id", projectAddr, "id"),
					resource.TestCheckResourceAttr(serverAddr, "addresses.#", "0"),
					testAccCheckServerHasNoPublicIP(serverAddr, projectAddr),
				),
			},
		},
	})
}

// The image comes from the new project's own list: a Linux one if there is
// one, otherwise the first.
func testAccCloProjectPrivateServerConf(name string) string {
	return fmt.Sprintf(`
resource "clo_project" "test" {
  display_name = %q
}

data "clo_project_images" "test" {
  project_id = clo_project.test.id
}

locals {
  linux_images = [for im in data.clo_project_images.test.result : im.id if lower(im.os_family) == "linux"]
  image_id     = coalescelist(local.linux_images, data.clo_project_images.test.result[*].id)[0]
}

resource "clo_compute_instance" "private" {
  project_id   = clo_project.test.id
  name         = "private"
  image_id     = local.image_id
  flavor_ram   = 4
  flavor_vcpus = 2
  block_device {
    size         = 10
    bootable     = true
    storage_type = "volume"
  }
}`, name)
}

// testAccCheckServerHasNoPublicIP checks the server has exactly one address,
// that it is internal, and that the project holds no public address at all.
func testAccCheckServerHasNoPublicIP(serverAddr, projectAddr string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ctx := context.Background()
		cli := testAccProvider.Meta().(*providerMeta).v3
		srv, err := cli.GetServer(ctx, s.RootModule().Resources[serverAddr].Primary.ID)
		if err != nil {
			return err
		}
		if len(srv.Addresses) != 1 {
			return fmt.Errorf("server has %d addresses, want exactly 1 internal address", len(srv.Addresses))
		}
		a, err := cli.GetAddress(ctx, srv.Addresses[0])
		if err != nil {
			return err
		}
		if a.External {
			return fmt.Errorf("server address %s (%s) is public, want internal", a.ID, a.Address)
		}

		addrs, err := cli.ListAddresses(ctx, s.RootModule().Resources[projectAddr].Primary.ID)
		if err != nil {
			return err
		}
		for _, pa := range addrs {
			if pa.External {
				return fmt.Errorf("project has public address %s (%s), want none", pa.ID, pa.Address)
			}
		}
		return nil
	}
}
