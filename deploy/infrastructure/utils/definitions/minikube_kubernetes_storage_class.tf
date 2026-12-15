variable "minikube_kubernetes_storage_class" {
  type        = string
  default     = "standard"
  description = <<-EOT
  Minikube storage class used for the datastore persistent volumes.
  Minikube provisions a single `standard` storage class (hostpath provisioner);
  check the values available on the cluster with `kubectl get storageclass`.

  Example: `standard`
  EOT
}