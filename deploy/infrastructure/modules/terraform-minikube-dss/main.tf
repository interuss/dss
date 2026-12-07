locals {
  # The minikube module currently supports the raft datastore only
  datastore_type = var.datastore_type == "raft" ? var.datastore_type : fail("the terraform-minikube-dss module currently supports the raft datastore only")
}

module "terraform-minikube-kubernetes" {
  source = "../../dependencies/terraform-minikube-kubernetes"

  minikube_kubernetes_context_name = var.minikube_kubernetes_context_name
  kubernetes_namespace             = var.kubernetes_namespace
  datastore_type                   = local.datastore_type
  node_count                       = var.node_count
}

module "terraform-commons-dss" {
  # See variables.tf for variables description.
  cluster_name                   = var.cluster_name
  image                          = var.image
  kubernetes_namespace           = var.kubernetes_namespace
  kubernetes_storage_class       = var.minikube_kubernetes_storage_class
  app_hostname                   = var.app_hostname
  psp_role_ref                   = var.psp_role_ref
  crdb_image_tag                 = var.crdb_image_tag
  crdb_cluster_name              = var.crdb_cluster_name
  crdb_cache                     = var.crdb_cache
  crdb_max_sql_memory            = var.crdb_max_sql_memory
  crdb_cpu_request               = var.crdb_cpu_request
  crdb_memory_request            = var.crdb_memory_request
  crdb_cpu_limit                 = var.crdb_cpu_limit
  crdb_memory_limit              = var.crdb_memory_limit
  crdb_env                       = var.crdb_env
  crdb_enable_liveness_probe     = var.crdb_enable_liveness_probe
  crdb_enable_readiness_probe    = var.crdb_enable_readiness_probe
  core_service_cpu_request       = var.core_service_cpu_request
  core_service_memory_request    = var.core_service_memory_request
  core_service_cpu_limit         = var.core_service_cpu_limit
  core_service_memory_limit      = var.core_service_memory_limit
  core_service_env               = var.core_service_env
  gcp_prof_service_name          = var.gcp_prof_service_name
  db_hostname_suffix             = module.terraform-minikube-kubernetes.db_hostname_suffix
  datastore_type                 = local.datastore_type
  datastore_max_open_conns       = var.datastore_max_open_conns
  dump_requests                  = var.dump_requests
  idle_timeout                   = var.idle_timeout
  should_init                    = var.should_init
  desired_rid_db_version         = var.desired_rid_db_version
  desired_scd_db_version         = var.desired_scd_db_version
  desired_aux_db_version         = var.desired_aux_db_version
  schema_manager_enabled         = var.schema_manager_enabled
  schema_manager_image           = var.schema_manager_image
  authorization                  = var.authorization
  locality                       = var.locality
  image_pull_secret              = var.image_pull_secret
  core_service_image_pull_policy = var.core_service_image_pull_policy
  crdb_external_nodes            = var.crdb_external_nodes
  yugabyte_cloud                 = var.yugabyte_cloud
  yugabyte_region                = var.yugabyte_region
  yugabyte_zone                  = var.yugabyte_zone
  yugabyte_light_resources       = var.yugabyte_light_resources
  yugabyte_external_nodes        = var.yugabyte_external_nodes
  raft_cluster_id                = var.raft_cluster_id
  raft_port                      = var.raft_port
  raft_tls_secret                = var.raft_tls_secret
  raft_storage_size              = var.raft_storage_size
  raft_automatic_bootstrap       = var.raft_automatic_bootstrap
  raft_automatic_bootstrap_nodes = var.raft_automatic_bootstrap_nodes
  certificates_organization      = var.certificates_organization
  node_count                     = var.node_count

  kubernetes_cloud_provider_name = module.terraform-minikube-kubernetes.kubernetes_cloud_provider_name
  kubernetes_context_name        = var.minikube_kubernetes_context_name
  kubernetes_get_credentials_cmd = module.terraform-minikube-kubernetes.kubernetes_get_credentials_cmd
  kubernetes_api_endpoint        = module.terraform-minikube-kubernetes.kubernetes_api_endpoint
  nodes_public_address_template  = module.terraform-minikube-kubernetes.nodes_public_address_template

  # Raft-only module: no cockroachdb or yugabyte nodes.
  crdb_internal_nodes              = []
  yugabyte_internal_masters_nodes  = []
  yugabyte_internal_tservers_nodes = []
  raft_internal_nodes              = module.terraform-minikube-kubernetes.raft_addresses

  ip_gateway    = module.terraform-minikube-kubernetes.ip_gateway
  ip_prometheus = module.terraform-minikube-kubernetes.ip_prometheus

  evict_enable_scd_cron                = var.evict_enable_scd_cron
  evict_scd_schedule                   = var.evict_scd_schedule
  evict_scd_ttl                        = var.evict_scd_ttl
  evict_scd_timeout                    = var.evict_scd_timeout
  evict_scd_limit                      = var.evict_scd_limit
  evict_scd_batch_size                 = var.evict_scd_batch_size
  evict_scd_operational_intents        = var.evict_scd_operational_intents
  evict_scd_subscriptions              = var.evict_scd_subscriptions
  evict_enable_rid_cron                = var.evict_enable_rid_cron
  evict_rid_schedule                   = var.evict_rid_schedule
  evict_rid_ttl                        = var.evict_rid_ttl
  evict_rid_timeout                    = var.evict_rid_timeout
  evict_rid_limit                      = var.evict_rid_limit
  evict_rid_batch_size                 = var.evict_rid_batch_size
  evict_rid_isas                       = var.evict_rid_isas
  evict_rid_subscriptions              = var.evict_rid_subscriptions
  enable_monitoring                    = var.enable_monitoring
  alerting                             = var.alerting
  enable_rid                           = var.enable_rid
  enable_scd                           = var.enable_scd
  enable_scd_global_lock               = var.enable_scd_global_lock
  enable_time_based_notification_index = var.enable_time_based_notification_index
  enable_dss_metrics                   = var.enable_dss_metrics
  prometheus_hostname                  = var.prometheus_hostname

  source = "../../dependencies/terraform-commons-dss"
}
