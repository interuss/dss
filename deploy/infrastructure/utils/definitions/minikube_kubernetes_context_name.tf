variable "minikube_kubernetes_context_name" {
  type        = string
  description = <<-EOT
  Name of the minikube profile to deploy to (= its kubectl context name, see
  `minikube profile list`).

  Example: `dss-local-cluster`
  EOT
}