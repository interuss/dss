# This file is an example, please adapt it to your configuration.
# See TFVARS.md for the full set of variables and related descriptions.

# AWS account
aws_region = "eu-west-1"

# DNS Management
aws_route53_zone_id = "Z01551234567890123456"

# Hostnames
app_hostname       = "dss.interuss.example.com"
db_hostname_suffix = "db.interuss.example.com"

# Kubernetes configuration
cluster_name                 = "dss-dev-ew1"
kubernetes_version           = 1.36
node_count                   = 3
aws_instance_type            = "t3.medium"
aws_kubernetes_storage_class = "gp3"

# DSS configuration
image = "docker.io/interuss/dss:v0.25.0" # See https://hub.docker.com/r/interuss/dss/tags for official image releases.
authorization = {
  public_key_pem_path = "/test-certs/auth2.pem"
}
idle_timeout = "360s" # Greater than the 350s idle timeout of the AWS Network Load Balancer TLS listener.

# Datastore
datastore_type = "cockroachdb"

# CockroachDB
crdb_image_tag      = "v24.1.3"
crdb_cluster_name   = "interuss-example"
locality            = "zone=interuss_dss-aws-ew1"
crdb_external_nodes = []
should_init         = true

# Yugabyte
yugabyte_region          = "aws-uss-1"
yugabyte_zone            = "aws-uss-1"
yugabyte_light_resources = false
yugabyte_external_nodes  = []

# Monitoring
enable_monitoring = false
# prometheus_hostname             = "prometheus.dss.interuss.example.com"
