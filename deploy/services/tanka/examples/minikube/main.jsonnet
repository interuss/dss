# The path used in imports below must be updated to point to /deploy/services/tanka/

local dss = import '../dss.libsonnet';
local metadataBase = import '../metadata_base.libsonnet';

local metadata = metadataBase {
  cloud_provider: 'minikube',
  namespace: 'default',
  clusterName: 'dss-local-cluster',
  single_cluster: true,
  enableScd: true,
  enableScdGlobalLock: false,
  enableTimeBasedNotificationIndex: false,
  enableDssMetrics: false,
  datastore: 'yugabyte',
  datastoreMaxOpenConns: 4,
  locality: 'zone=minikube',
  cockroach+: {
    image: 'cockroachdb/cockroach:v24.1.3@sha256:1936a3bf5a7121bca0ae78094f87073b96a513369661279698f6ef3985d4eb63',
    nodeIPs: ['', '', ''],
    shouldInit: true,
  },
  yugabyte+: {
    image: 'interuss/yugabyte:2025.1.2.1-interuss@sha256:be167ef273d53fc8d8772e81b773d43d5dcef042aa2054aa374f9dfe4210038a',
    masterNodeIPs: ['', '', ''],
    tserverNodeIPs: ['', '', ''],
    placement: {
      cloud: 'cloud-1',
      region: 'uss-1',
      zone: 'zone-1',
    },
  },
  backend+: {
    ipName: 'VAR_INGRESS_NAME',
    image: 'docker.io/interuss-local/dss:latest',
    pubKeys: ['/test-certs/auth2.pem'],
    hostname: 'local',
    publicEndpoint: 'http://127.0.0.1:8888',
    dumpRequests: false,
  },
  schema_manager+: {
    enable: true,
    image: 'docker.io/interuss-local/dss:latest',
    desired_rid_db_version: '1.0.1',
    desired_scd_db_version: '1.1.1',
    desired_aux_db_version: '1.1.0',
  },
  evict+: {
    scd+: {
      enable_cron: false,
      schedule: "",
      ttl: "2688h",
      timeout: "",
      limit: 0,
      batch_size: 0,
      operational_intents: true,
      subscriptions: true,
    },
    rid+: {
      enable_cron: true,
      schedule: "",
      ttl: "30m",
      timeout: "",
      limit: 0,
      batch_size: 0,
      ISAs: true,
      subscriptions: true,
    },
  },
};

dss.all(metadata)
