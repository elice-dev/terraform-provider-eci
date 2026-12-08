resource "eci_kubernetes_node_pool" "workers" {
  cluster_id      = eci_kubernetes_cluster.my_cluster.id
  name            = "workers"
  target_replicas = 3

  node_pool_spec = {
    image_id         = "2c4e6a8b-0d1f-4e3a-9b5c-7d9e1f3a5b7c"
    storage_size_gib = 100
    pricing_ids = {
      vm_allocation = data.eci_pricing.vm_pricing.id
      block_storage = data.eci_pricing.storage_pricing.id
      public_ip     = data.eci_pricing.ip_pricing.id
    }
  }

  username = "elice"
  password = var.node_password

  tags = {
    "created-by" : "terraform"
  }
}

# GPU nodes that mount a parallel file system at /mnt/pfs and talk over the GPU fabric
# of a virtual cluster. The image needs the vastnfs client (keyword "vastnfs").
resource "eci_kubernetes_node_pool" "gpu" {
  cluster_id      = eci_kubernetes_cluster.my_cluster.id
  name            = "gpu"
  target_version  = "v1.36.0"
  target_replicas = 2

  node_pool_spec = {
    image_id         = "4b6d8f0a-2c3e-4f5a-8b7c-9d0e1f2a3b4c"
    storage_size_gib = 200
    pricing_ids = {
      vm_allocation = var.gpu_pricing_id # pricing of the GPU instance type of the virtual cluster
      block_storage = data.eci_pricing.storage_pricing.id
      public_ip     = data.eci_pricing.ip_pricing.id
    }
    parallel_file_system_id = "5c7e9a1b-3d4f-4a6b-9c8d-0e1f2a3b4c5d"
    virtual_cluster_id      = "6d8f0b2c-4e5a-4b7c-8d9e-1f2a3b4c5d6e"
  }

  username = "elice"
  password = var.node_password

  tags = {}
}
