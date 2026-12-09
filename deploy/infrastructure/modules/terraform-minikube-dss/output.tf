output "generated_files_location" {
  value = module.terraform-commons-dss.generated_files_location
}

output "workspace_location" {
  value = module.terraform-commons-dss.workspace_location
}

output "cluster_context" {
  value = var.minikube_kubernetes_context_name
}

# This module only supports the raft datastore. The output exists to host
# the precondition that enforces it at plan time.
output "datastore_type" {
  value = var.datastore_type

  precondition {
    condition     = var.datastore_type == "raft"
    error_message = "The terraform-minikube-dss module currently supports the raft datastore only (got \"${var.datastore_type}\")."
  }
}
