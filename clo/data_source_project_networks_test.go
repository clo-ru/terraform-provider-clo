package clo

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
)

// TestAccCloProjectNetworks_basic reads the networks of the test project
// (CLO_API_PROJECT_ID). Every project gets a default L3 network when it is
// created, so at least one ACTIVE L3 network must be listed. Read-only: it
// creates nothing.
func TestAccCloProjectNetworks_basic(t *testing.T) {
	skipIfNotAcc(t)
	projectID := os.Getenv("CLO_API_PROJECT_ID")
	ds := "data.clo_project_networks.test"

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccCloPreCheck(t) },
		ProviderFactories: testAccProviders,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "clo_project_networks" "test" {
  project_id = %q
}`, projectID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "id", projectID),
					resource.TestCheckTypeSetElemNestedAttrs(ds, "result.*", map[string]string{"mode": "L3", "status": "ACTIVE"}),
					resource.TestCheckResourceAttrSet(ds, "result.0.id"),
					resource.TestCheckResourceAttrSet(ds, "result.0.subnet_address"),
				),
			},
		},
	})
}
