# This file is an example, please adapt it to your configuration.
# See TFVARS.md for full set of variables and related descriptions.

# Google account
google_project_name = "interuss-deploy-example"
google_zone         = "europe-west6-a"


# DNS
google_dns_managed_zone_name = "interuss-example-com"
app_hostname                 = "dss.interuss.example.com"
db_hostname_suffix           = "db.interuss.example.com"

# Kubernetes configuration
cluster_name                    = "dss-dev-w6a"
kubernetes_version              = 1.36
node_count                      = 3
google_machine_type             = "e2-medium"
google_kubernetes_storage_class = "standard"

# DSS configuration
image             = "docker.io/interuss/dss:v0.25.0" # See https://hub.docker.com/r/interuss/dss/tags for official image releases.
image_pull_secret = ""
authorization = {
  public_key_pem_path = "/test-certs/auth2.pem"
}
idle_timeout = "620s" # Greater than the 600s backend keepalive timeout of the Google Cloud load balancer.

# Datastore
datastore_type = "cockroachdb"

# CockroachDB
crdb_image_tag      = "v24.1.3"
crdb_cluster_name   = "interuss-example"
locality            = "zone=interuss_dss-dev-w6a"
crdb_external_nodes = []
should_init         = true

# Yugabyte
yugabyte_region          = "gcp-uss-1"
yugabyte_zone            = "gcp-uss-1"
yugabyte_light_resources = false
yugabyte_external_nodes  = []

# Monitoring
enable_monitoring = false
# prometheus_hostname             = "prometheus.dss.interuss.example.com"
