variable "minikube_kubernetes_context_name" {
  type        = string
  description = <<-EOT
  Name of the minikube profile to deploy to (= its kubectl context name, see
  `minikube profile list`). The generated Tanka environment targets this context
  by name (spec.contextNames) and the generated scripts use it as kubectl
  --context, so the deployment never relies on the currently active kubectl
  context.

  Example: `dss-local-cluster`
  EOT
}