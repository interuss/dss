output "kubernetes_cloud_provider_name" {
  value = "minikube"
}

output "kubernetes_get_credentials_cmd" {
  value = "minikube update-context --profile ${var.minikube_kubernetes_context_name}"
}

output "kubernetes_api_endpoint" {
  # Empty: the profile endpoint is ephemeral and not host-reachable, so the
  # generated Tanka environment targets the cluster by context name instead.
  value = ""
}

output "ip_gateway" {
  value = ""
}

output "ip_prometheus" {
  value = ""
}

output "raft_addresses" {
  value = local.self_contained_raft_nodes
}

output "nodes_public_address_template" {
  value = "raft-external-node-<ID>.${local.in_cluster_dns_suffix}"
}

# The in-cluster DNS suffix doubles as the datastore hostname suffix: raft nodes
# are addressed through in-cluster Service names, never through public DNS.
output "db_hostname_suffix" {
  value = local.in_cluster_dns_suffix
}
