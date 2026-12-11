# The cluster already exists as a minikube profile: nothing is created here

locals {
  # In-cluster DNS suffix shared by the raft peer endpoints and the node certificate SANs
  in_cluster_dns_suffix = "${var.kubernetes_namespace}.svc.cluster.local"

  # In-cluster peer endpoint of each node: an empty IP means an internal ClusterIP Service
  self_contained_raft_nodes = [
    for i in range(var.node_count) : {
      expected_dns    = "raft-external-node-${i}.${local.in_cluster_dns_suffix}"
      address         = ""
      loadbalancer_ip = ""
    }
  ]
}
