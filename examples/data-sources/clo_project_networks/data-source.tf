data "clo_project_networks" "this" {
  project_id = "e9ff0f7-0b8c-4ec5-a0a4-e30ce0db287"
}

# Connect a virtual router to all of the project's L3 networks.
resource "clo_network_vrouter" "edge" {
  project_id       = "e9ff0f7-0b8c-4ec5-a0a4-e30ce0db287"
  name             = "edge"
  private_networks = [for n in data.clo_project_networks.this.result : n.id if n.mode == "L3"]
}
