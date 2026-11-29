resource "clo_compute_instance" "myserv" {
  project_id = "e9ff0f7-0b8c-4ec5-a0a4-e30ce0db287"
  # name can be changed to rename the instance in place. Power is managed
  # separately with the clo_compute_instance_power resource.
  name         = "my_server"
  flavor_ram   = 4
  flavor_vcpus = 2
  image_id     = "2d6270-c4b6-4d2c-b238-8fa58f35634d"
  block_device {
    bootable     = true
    storage_type = "volume"
    size         = 40
  }
  addresses {
    version         = 4
    external        = true
    ddos_protection = false
  }
}

# Bootstrapping with cloud-init. user_data replaces the platform's generated
# cloud-init, so it can't be combined with keypairs or recipe_id: put SSH keys
# in the cloud-config instead. Changing user_data recreates the instance.
resource "clo_compute_instance" "web" {
  project_id   = "e9ff0f7-0b8c-4ec5-a0a4-e30ce0db287"
  name         = "web"
  flavor_ram   = 4
  flavor_vcpus = 2
  image_id     = "2d6270-c4b6-4d2c-b238-8fa58f35634d"
  user_data    = <<-EOT
    #cloud-config
    ssh_authorized_keys:
      - ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAI... admin@example.com
    packages:
      - nginx
  EOT
  block_device {
    bootable     = true
    storage_type = "volume"
    size         = 20
  }
  addresses {
    version         = 4
    external        = true
    ddos_protection = false
  }
}
