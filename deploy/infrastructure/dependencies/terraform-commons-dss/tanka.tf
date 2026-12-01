locals {
  tanka_workspace_location = abspath("${path.module}/../../../../deploy/services/tanka/workspace/${local.workspace_folder}")
}

resource "local_file" "tanka_config_main" {
  content = templatefile("${path.module}/templates/main.jsonnet.tmp", {
    VAR_NAMESPACE                            = var.kubernetes_namespace
    VAR_CLUSTER_CONTEXT                      = var.kubernetes_context_name
    VAR_ENABLE_RID                           = var.enable_rid
    VAR_ENABLE_SCD                           = var.enable_scd
    VAR_ENABLE_SCD_GLOBAL_LOCK               = var.enable_scd_global_lock
    VAR_ENABLE_TIME_BASED_NOTIFICATION_INDEX = var.enable_time_based_notification_index
    VAR_ENABLE_DSS_METRICS                   = var.enable_dss_metrics
    VAR_ENABLE_MONITORING                    = var.enable_monitoring
    VAR_DB_HOSTNAME_SUFFIX                   = var.db_hostname_suffix
    VAR_LOCALITY                             = var.locality
    VAR_DATASTORE                            = var.datastore_type
    VAR_DATASTORE_MAX_OPEN_CONNS             = var.datastore_max_open_conns
    VAR_DUMP_REQUESTS                        = var.dump_requests
    VAR_IDLE_TIMEOUT                         = var.idle_timeout
    VAR_CRDB_NODE_IPS                        = join(",", [for i in var.crdb_internal_nodes[*].loadbalancer_ip : "'${i}'"])
    VAR_INGRESS_NAME                         = var.ip_gateway
    VAR_CRDB_EXTERNAL_NODES                  = join(",", [for a in var.crdb_external_nodes : "'${a}'"])
    VAR_STORAGE_CLASS                        = var.kubernetes_storage_class
    VAR_DOCKER_IMAGE_NAME                    = var.image
    VAR_CORE_SERVICE_IMAGE_PULL_POLICY       = var.core_service_image_pull_policy
    VAR_CORE_SERVICE_CPU_REQUEST             = var.core_service_cpu_request
    VAR_CORE_SERVICE_MEMORY_REQUEST          = var.core_service_memory_request
    VAR_CORE_SERVICE_CPU_LIMIT               = var.core_service_cpu_limit
    VAR_CORE_SERVICE_MEMORY_LIMIT            = var.core_service_memory_limit
    VAR_CORE_SERVICE_ENV                     = var.core_service_env
    VAR_GCP_PROF_SERVICE_NAME                = var.gcp_prof_service_name
    VAR_CRDB_DOCKER_IMAGE_NAME               = "cockroachdb/cockroach:${var.crdb_image_tag}"
    VAR_CRDB_CLUSTER_NAME                    = var.crdb_cluster_name
    VAR_CRDB_CACHE                           = var.crdb_cache
    VAR_CRDB_MAX_SQL_MEMORY                  = var.crdb_max_sql_memory
    VAR_CRDB_CPU_REQUEST                     = var.crdb_cpu_request
    VAR_CRDB_MEMORY_REQUEST                  = var.crdb_memory_request
    VAR_CRDB_CPU_LIMIT                       = var.crdb_cpu_limit
    VAR_CRDB_MEMORY_LIMIT                    = var.crdb_memory_limit
    VAR_CRDB_ENV                             = var.crdb_env
    VAR_CRDB_ENABLE_LIVENESS_PROBE           = var.crdb_enable_liveness_probe
    VAR_CRDB_ENABLE_READINESS_PROBE          = var.crdb_enable_readiness_probe
    VAR_YUGABYTE_CLOUD                       = var.yugabyte_cloud
    VAR_YUGABYTE_REGION                      = var.yugabyte_region
    VAR_YUGABYTE_ZONE                        = var.yugabyte_zone
    VAR_YUGABYTE_MASTER_NODE_IPS             = join(",", [for a in var.yugabyte_internal_masters_nodes[*].loadbalancer_ip : "'${a}'"])
    VAR_YUGABYTE_TSERVER_NODE_IPS            = join(",", [for a in var.yugabyte_internal_tservers_nodes[*].loadbalancer_ip : "'${a}'"])
    VAR_YUGABYTE_MASTER_ADDRESSES            = join(",", [for m in concat([for i in range(var.node_count) : format("%s.master.${var.db_hostname_suffix}", i)], var.yugabyte_external_nodes) : "'${m}'"])
    VAR_YUGABYTE_MASTER_BIND_ADDRESS         = "$${HOSTNAMENO}.master.${var.db_hostname_suffix}"
    VAR_YUGABYTE_TSERVER_BIND_ADDRESS        = "$${HOSTNAMENO}.tserver.${var.db_hostname_suffix}"
    VAR_YUGABYTE_DOCKER_IMAGE_NAME           = "interuss/yugabyte:2025.1.2.1-interuss@sha256:be167ef273d53fc8d8772e81b773d43d5dcef042aa2054aa374f9dfe4210038a" // TODO: This should be an option
    VAR_YUGABYTE_LIGHT_RESOURCES             = var.yugabyte_light_resources
    VAR_RAFT_NODES                           = [for i, n in local.raft_nodes : merge(n, { ip = var.raft_internal_nodes[i].loadbalancer_ip })]
    VAR_RAFT_CLUSTER_ID                      = var.raft_cluster_id
    VAR_RAFT_TLS_SECRET                      = var.raft_tls_secret
    VAR_RAFT_STORAGE_SIZE                    = var.raft_storage_size
    VAR_RAFT_AUTOMATIC_BOOTSTRAP             = var.raft_automatic_bootstrap
    VAR_RAFT_AUTOMATIC_BOOTSTRAP_NODES       = join(",", [for n in var.raft_automatic_bootstrap_nodes : "'${n}'"])
    VAR_APP_HOSTNAME                         = var.app_hostname
    VAR_PUBLIC_KEY_PEM_PATH                  = var.authorization.public_key_pem_path != null ? var.authorization.public_key_pem_path : ""
    VAR_JWKS_ENDPOINT                        = var.authorization.jwks != null ? var.authorization.jwks.endpoint : ""
    VAR_JWKS_KEY_ID                          = var.authorization.jwks != null ? var.authorization.jwks.key_id : ""
    VAR_JWKS_REFRESH_INTERVAL                = var.authorization.jwks != null && var.authorization.jwks.refresh_interval != null ? var.authorization.jwks.refresh_interval : ""
    VAR_JWKS_KEY_TTL                         = var.authorization.jwks != null && var.authorization.jwks.key_ttl != null ? var.authorization.jwks.key_ttl : ""
    VAR_DESIRED_RID_DB_VERSION               = local.rid_db_schema
    VAR_DESIRED_SCD_DB_VERSION               = local.scd_db_schema
    VAR_DESIRED_AUX_DB_VERSION               = local.aux_db_schema
    VAR_SCHEMA_MANAGER_ENABLED               = var.schema_manager_enabled
    VAR_SCHEMA_MANAGER_IMAGE                 = var.schema_manager_image != "" ? var.schema_manager_image : var.image
    VAR_SHOULD_INIT                          = var.should_init
    VAR_DOCKER_IMAGE_PULL_SECRET             = var.image_pull_secret != null ? var.image_pull_secret : ""
    VAR_CLOUD_PROVIDER                       = var.kubernetes_cloud_provider_name
    VAR_PSP_ROLE_REF                         = var.psp_role_ref
    VAR_CERT_NAME                            = var.gateway_cert_name
    VAR_SUBNET                               = var.workload_subnet
    VAR_SSL_POLICY                           = var.ssl_policy
    VAR_GOOGLE_PRESHARED_CERT                = var.google_preshared_cert
    VAR_EVICT_ENABLE_SCD_CRON                = var.evict_enable_scd_cron
    VAR_EVICT_SCD_SCHEDULE                   = local.evict_scd_schedule
    VAR_EVICT_SCD_TTL                        = var.evict_scd_ttl
    VAR_EVICT_SCD_TIMEOUT                    = var.evict_scd_timeout
    VAR_EVICT_SCD_LIMIT                      = var.evict_scd_limit
    VAR_EVICT_SCD_BATCH_SIZE                 = var.evict_scd_batch_size
    VAR_EVICT_SCD_ENABLE_OPERATIONAL_INTENTS = var.evict_scd_operational_intents
    VAR_EVICT_SCD_ENABLE_SUBSCRIPTIONS       = var.evict_scd_subscriptions
    VAR_EVICT_ENABLE_RID_CRON                = var.evict_enable_rid_cron
    VAR_EVICT_RID_SCHEDULE                   = local.evict_rid_schedule
    VAR_EVICT_RID_TTL                        = var.evict_rid_ttl
    VAR_EVICT_RID_TIMEOUT                    = var.evict_rid_timeout
    VAR_EVICT_RID_LIMIT                      = var.evict_rid_limit
    VAR_EVICT_RID_BATCH_SIZE                 = var.evict_rid_batch_size
    VAR_EVICT_RID_ENABLE_ISAS                = var.evict_rid_isas
    VAR_EVICT_RID_ENABLE_SUBSCRIPTIONS       = var.evict_rid_subscriptions
    VAR_PROMETHEUS_EXPOSE_EXTERNAL           = var.prometheus_hostname != ""
    VAR_PROMETHEUS_IP                        = var.ip_prometheus
    VAR_ALERT_ENABLE                         = var.alerting != null
    VAR_ALERT_SMTP_SMARTHOST                 = jsonencode(var.alerting != null ? var.alerting.smtp_smarthost : "")
    VAR_ALERT_SMTP_EMAIL                     = jsonencode(var.alerting != null ? var.alerting.smtp_email : "")
    VAR_ALERT_SMTP_PASSWORD                  = jsonencode(var.alerting != null ? var.alerting.smtp_password : "")
    VAR_ALERT_SMTP_DEST                      = jsonencode(var.alerting != null ? var.alerting.dest : "")
  })
  filename = "${local.tanka_workspace_location}/main.jsonnet"
}

resource "local_file" "tanka_config_spec" {
  content = templatefile("${path.module}/templates/spec.json.tmp", {
    namespace       = var.kubernetes_namespace
    cluster_context = var.kubernetes_context_name
    api_server      = var.kubernetes_api_endpoint
  })
  filename = "${local.tanka_workspace_location}/spec.json"
}
