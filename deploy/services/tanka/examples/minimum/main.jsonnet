
# The path used in imports below must be updated to point to /deploy/services/tanka/
local dss = import '../dss.libsonnet';
local metadataBase = import '../metadata_base.libsonnet';

// All VAR_* values below must be replaced with appropriate values; see
// https://interuss.github.io/dss/dev/deployment/services/ for more information.

local metadata = metadataBase {
  namespace: 'VAR_NAMESPACE',
  clusterName: 'VAR_CLUSTER_CONTEXT',
  single_cluster: false,
  enableScd: false, // <-- This boolean value is VAR_ENABLE_SCD
  enableScdGlobalLock: false, // <-- This boolean value is VAR_ENABLE_SCD_GLOBAL_LOCK
  enableTimeBasedNotificationIndex: false, // <-- This boolean value is VAR_ENABLE_TIME_BASED_NOTIFICATION_INDEX
  enableDssMetrics: false, // <-- This boolean value is VAR_ENABLE_DSS_METRICS
  datastore: 'VAR_DATASTORE',
  datastoreMaxOpenConns: 4, // <-- This integer value is VAR_DATASTORE_MAX_OPEN_CONNS
  locality: 'VAR_LOCALITY',
  cockroach+: {
    image: 'VAR_CRDB_DOCKER_IMAGE_NAME',
    hostnameSuffix: 'VAR_DB_HOSTNAME_SUFFIX',
    nodeIPs: ['VAR_CRDB_NODE_IP1', 'VAR_CRDB_NODE_IP2', 'VAR_CRDB_NODE_IP3'],
    shouldInit: false, // <-- This boolean value is VAR_SHOULD_INIT
    JoinExisting: ['VAR_CRDB_EXTERNAL_NODE1', 'VAR_CRDB_EXTERNAL_NODE2', 'VAR_CRDB_EXTERNAL_NODE3' ],
    storageClass: 'VAR_STORAGE_CLASS',
  },
  yugabyte+: {
    image: 'VAR_YUGABYTE_DOCKER_IMAGE_NAME',
    storageClass: 'VAR_STORAGE_CLASS',
    masterNodeIPs: ['VAR_YUGABYTE_MASTER_NODE_IP1', 'VAR_YUGABYTE_MASTER_NODE_IP2', 'VAR_YUGABYTE_MASTER_NODE_IP3'],
    tserverNodeIPs: ['VAR_YUGABYTE_TSERVER_NODE_IP1', 'VAR_YUGABYTE_TSERVER_NODE_IP2', 'VAR_YUGABYTE_TSERVER_NODE_IP3'],
    masterAddresses: ['VAR_YUGABYTE_MASTER_ADDRESS1', 'VAR_YUGABYTE_MASTER_ADDRESS2', 'VAR_YUGABYTE_MASTER_ADDRESS3'],
    master: {
      rpc_bind_addresses: "VAR_YUGABYTE_MASTER_BIND_ADDRESS",
      server_broadcast_addresses: "VAR_YUGABYTE_MASTER_BIND_ADDRESS",
    },
    tserver: {
      rpc_bind_addresses: "VAR_YUGABYTE_TSERVER_BIND_ADDRESS",
      server_broadcast_addresses: "VAR_YUGABYTE_TSERVER_BIND_ADDRESS",
    },
    fix_27367_issue: false, // <- This boolean value is VAR_YUGABYTE_FIX_27367_ISSUE
    light_resources: false, // <- This boolean value is VAR_YUGABYTE_LIGHT_RESOURCES
    placement: {
      cloud: 'VAR_YUGABYTE_CLOUD',
      region: 'VAR_YUGABYTE_REGION',
      zone: 'VAR_YUGABYTE_ZONE',
    },
  },
  raft+: {
    nodes: [
      { endpoint: 'VAR_RAFT_NODE_ENDPOINT1', ip: 'VAR_RAFT_NODE_IP1' },
      { endpoint: 'VAR_RAFT_NODE_ENDPOINT2', ip: 'VAR_RAFT_NODE_IP2' },
      { endpoint: 'VAR_RAFT_NODE_ENDPOINT3', ip: 'VAR_RAFT_NODE_IP3' },
    ],
    clusterID: 1, // <-- This integer value is VAR_RAFT_CLUSTER_ID
    tlsSecret: 'VAR_RAFT_TLS_SECRET',
    automaticBootstrap: false, // <-- This boolean value is VAR_RAFT_AUTOMATIC_BOOTSTRAP
    automaticBootstrapNodes: ['VAR_RAFT_AUTOMATIC_BOOTSTRAP_NODE1'],
    storage+: {
      size: 'VAR_RAFT_STORAGE_SIZE',
      storageClass: 'VAR_STORAGE_CLASS',
    },
  },
  backend+: {
    ipName: 'VAR_INGRESS_NAME',
    image: 'VAR_DOCKER_IMAGE_NAME',
    pubKeys: ['VAR_PUBLIC_KEY_PEM_PATH'],
    jwksEndpoint: 'VAR_JWKS_ENDPOINT',
    jwksKeyIds: ['VAR_JWKS_KEY_ID'],
    jwksRefreshInterval: 'VAR_JWKS_REFRESH_INTERVAL',
    jwksKeyTtl: 'VAR_JWKS_KEY_TTL',
    hostname: 'VAR_APP_HOSTNAME',
    publicEndpoint: 'VAR_PUBLIC_ENDPOINT',
    dumpRequests: false,
    idleTimeout: 'VAR_IDLE_TIMEOUT',
    sslPolicy: 'VAR_SSL_POLICY'
  },
  schema_manager+: {
    enable: false, // <-- this boolean value is VAR_ENABLE_SCHEMA_MANAGER
    image: 'VAR_DOCKER_IMAGE_NAME',
    desired_rid_db_version: '4.1.0',
    desired_scd_db_version: '3.4.1',
    desired_aux_db_version: '1.1.0',
  },
  prometheus+: {
    storageClass: 'VAR_STORAGE_CLASS',
  },
  evict+: {
    scd+: {
      enable_cron: false, // <-- this boolean value is VAR_EVICT_ENABLE_SCD_CRON
      schedule: "VAR_EVICT_SCD_SCHEDULE",
      ttl: "VAR_EVICT_SCD_TTL",
      timeout: "VAR_EVICT_SCD_TIMEOUT",
      limit: 0, // <-- this integer value is VAR_EVICT_SCD_LIMIT
      batch_size: 0, // <-- this integer value is VAR_EVICT_SCD_BATCH_SIZE
      operational_intents: true, // <-- this boolean value is VAR_EVICT_SCD_ENABLE_OPERATIONAL_INTENTS
      subscriptions: true, // <-- this boolean value is VAR_EVICT_SCD_ENABLE_SUBSCRIPTIONS
    },
    rid+: {
      enable_cron: true, // <-- this boolean value is VAR_EVICT_ENABLE_RID_CRON
      schedule: "VAR_EVICT_RID_SCHEDULE",
      ttl: "VAR_EVICT_RID_TTL",
      timeout: "VAR_EVICT_RID_TIMEOUT",
      limit: 0, // <-- this integer value is VAR_EVICT_RID_LIMIT
      batch_size: 0, // <-- this integer value is VAR_EVICT_RID_BATCH_SIZE
      ISAs: true, // <-- this boolean value is VAR_EVICT_RID_ENABLE_ISAS
      subscriptions: true, // <-- this boolean value is VAR_EVICT_RID_ENABLE_SUBSCRIPTIONS
    },
  },
//  image_pull_secret: 'VAR_DOCKER_IMAGE_PULL_SECRET'
};

dss.all(metadata)
