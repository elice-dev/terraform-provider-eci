resource "eci_virtual_machine_group" "my_virtual_machine_group" {
  name           = "my-vm-group"
  placement_type = "spread"
  tags = {
    "created-by" : "terraform"
  }
}
