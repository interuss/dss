# Variables used to interface with other modules of type terraform-*-kubernetes.

variable "kubernetes_cloud_provider_name" {
  type        = string
  description = "Cloud provider name"
}

variable "kubernetes_get_credentials_cmd" {
  type        = string
  description = "Command to get credentials to access the Kubernetes cluster"
}

variable "kubernetes_context_name" {
  type        = string
  description = "Cluster context name used by kubectl to access the Kubernetes cluster"
}

variable "kubernetes_api_endpoint" {
  type        = string
  description = "Kubernetes cluster API endpoint"
}

# Hostnames and DNS
variable "crdb_internal_nodes" {
  type = list(object({
    expected_dns    = string
    address         = string
    loadbalancer_ip = string
  }))
  description = "List of the IP addresses and related dns for the Cockroach DB nodes"
}

variable "yugabyte_internal_masters_nodes" {
  type = list(object({
    expected_dns    = string
    address         = string
    loadbalancer_ip = string
  }))
  description = "List of the IP addresses and related dns for the Yugabyte DB master nodes"
}

variable "yugabyte_internal_tservers_nodes" {
  type = list(object({
    expected_dns    = string
    address         = string
    loadbalancer_ip = string
  }))
  description = "List of the IP addresses and related dns for the Yugabyte DB tserver nodes"
}

variable "raft_internal_nodes" {
  type = list(object({
    expected_dns    = string
    address         = string
    loadbalancer_ip = string
  }))
  description = "List of the IP addresses and related dns for the Raft nodes"
}

variable "nodes_public_address_template" {
  type        = string
  description = "Template for the --nodes-public-address argument of the datastore node certificates, with <ID> (and <TYPE>, i.e. master/tserver for yugabyte) placeholders. It must produce the same host as the datastore peer endpoints, so the certificate SANs match the addresses the peers dial."
}

variable "ip_gateway" {
  type        = string
  description = "IP of the gateway used by the DSS service"
}

variable "ip_prometheus" {
  type        = string
  description = "IP of the gateway used by prometheus"
}

variable "kubernetes_storage_class" {
  type        = string
  description = <<-EOT
  Kubernetes Storage Class to use for CockroachDB and Prometheus volumes. You can
  check your cluster's possible values with `kubectl get storageclass`.
  This value is provided by the cloud provider specific variable `*_kubernetes_storage_class`.

  Example: value of `var.google_kubernetes_storage_class`
  EOT
}

variable "gateway_cert_name" {
  type        = string
  description = "Only required for AWS cloud provider. Certificate reference used by the DSS Gateway. For AWS, provide the ARN of the certificate."
  default     = ""
}

variable "workload_subnet" {
  type        = string
  description = "Only required for AWS cloud provider. Subnet where the kubernetes worker nodes is deployed. For AWS, provide the name or the id of the workload_subnet"
  default     = ""
}

variable "google_preshared_cert" {
  type        = string
  description = "Only used by Google cloud provider. Name of the pre-shared certificate used by the DSS Gateway Ingress instead of a Google-managed certificate."
  default     = ""
}

variable "ssl_policy" {
  type        = string
  description = "Only required for Google cloud provider. Name of the SSL policy created for the DSS Gateway Ingress."
  default     = ""
}
