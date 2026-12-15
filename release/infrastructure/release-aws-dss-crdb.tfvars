# AWS account
aws_region = "us-east-2"

# DNS Management
aws_route53_zone_id = "$ZONE_ID"

# Hostnames
app_hostname       = "dss.release-crdb.ci.aws-interuss.uspace.dev" # Remark: All endpoints are public and not a secret
db_hostname_suffix = "db.release-crdb.ci.aws-interuss.uspace.dev"

# Kubernetes configuration
cluster_name                 = "dss-r-crdb"
kubernetes_version           = 1.36
node_count                   = 3
aws_instance_type            = "m5.xlarge"
aws_kubernetes_storage_class = "gp3"

# DSS configuration
image = "$IMAGE"
authorization = {
  public_key_pem_path = "/test-certs/auth2.pem"
}
should_init  = true
idle_timeout = "360s"

# CockroachDB
crdb_image_tag      = "v24.1.3"
crdb_cluster_name   = "interuss-example"
locality            = "zone=interuss_dss-aws-ue2"
crdb_external_nodes = []

datastore_type = "cockroachdb"

evict_enable_scd_cron = true
evict_scd_schedule    = "*/2 * * * *"
evict_rid_schedule    = "*/2 * * * *"

prometheus_hostname = "prometheus.release-crdb.ci.aws-interuss.uspace.dev"
enable_monitoring   = true

enable_time_based_notification_index = true
