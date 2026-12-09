# This file is an example, please adapt it to your configuration.
# See TFVARS.gen.md for the full set of variables and related descriptions.

# Kubernetes configuration
# The minikube profile name of the cluster to deploy to (= kubectl context name).
# It keys the generated workspace
minikube_kubernetes_context_name = "dss-local-cluster"
# The name of the DSS instance
cluster_name                      = "dss-local-cluster"
node_count                        = 3
minikube_kubernetes_storage_class = "standard"

# Hostnames
# The JWT audience this DSS instance accepts: when generating test tokens with
# dummy-oauth, request them with the same value as intended_audience.
app_hostname = "dss-local-cluster"

# DSS configuration
image = "docker.io/interuss/dss" # See https://hub.docker.com/r/interuss/dss/tags for official image releases.
authorization = {
  public_key_pem_path = "/test-certs/auth2.pem" # Dummy public key shipped in the docker image.
}

# Datastore
datastore_type = "raft" # The minikube module currently supports the raft datastore only.
# Unique name of this DSS instance among the participants of a pool,
# in the form "zone=<ID>".
locality = "zone=dss-local-cluster"
# Required, but only meaningful for the cockroachdb datastore: inert with raft.
should_init = true

# Raft
raft_automatic_bootstrap = true # This instance creates the pool (bootstrap).
raft_storage_size        = "5Gi"
