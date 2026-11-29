resource "clo_project" "prod" {
  display_name = "prod"
  description  = "Production workloads"

  # Per-project caps. Once any limit blocks are set they are authoritative:
  # a cap you remove from here is removed from the project. max = 0 means
  # none of that resource are allowed.
  limit {
    name = "servers"
    max  = 10
  }
  limit {
    name = "addresses"
    max  = 4
  }

  # Switching the project off stops everything in it.
  enabled = true

  # Destroy fails while the project still contains resources. Set this to
  # true (and apply) to delete the project together with everything in it.
  force_destroy = false
}

resource "clo_compute_instance" "web" {
  project_id   = clo_project.prod.id
  name         = "web"
  flavor_ram   = 4
  flavor_vcpus = 2
  image_id     = "2d6270-c4b6-4d2c-b238-8fa58f35634d"
  block_device {
    bootable     = true
    storage_type = "volume"
    size         = 20
  }
}
