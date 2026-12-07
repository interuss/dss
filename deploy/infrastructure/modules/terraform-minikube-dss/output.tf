output "generated_files_location" {
  value = module.terraform-commons-dss.generated_files_location
}

output "workspace_location" {
  value = module.terraform-commons-dss.workspace_location
}

output "cluster_context" {
  value = var.minikube_kubernetes_context_name
}
