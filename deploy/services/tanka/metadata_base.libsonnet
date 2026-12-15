{
  cloud_provider: 'google', // Either google, aws or minikube
  namespace: error 'must supply namespace',
  clusterName: error 'must supply cluster name',
  environment: 'dev',
  // Set this field if you don't intend to ever join this instance with others.
  // This disables inter cluster crdb<->crdb access when set to true.
  single_cluster: false,
  enableRid: true,
  enableScd: false,
  enableScdGlobalLock: false,
  enableTimeBasedNotificationIndex: false,
  enableDssMetrics: false,
  enableMonitoring: true,
  datastore: 'cockroachdb',
  datastoreMaxOpenConns: 4,
  locality: error 'must supply locality',
  cockroach: {
    locality: '',
    hostnameSuffix: error 'must supply a hostnameSuffix, or override in statefulset',
    shouldInit: false,  // Set this to true if you are starting a new cluster.
    grpc_port: 26257,
    http_port: 8080,
    image: error 'must specify cockroach db image. Until DSS v0.16, the recommended CockroachDB image is `cockroachdb/cockroach:v21.2.7`. From DSS v0.17, the recommended CockroachDB image is cockroachdb/cockroach:v24.1.3. Example: cockroachdb/cockroach:v21.2.7',
    nodeIPs: error 'must supply the per-node ip addresses as an array', // For AWS, this array should contain the allocation id of the elastic ips.
    JoinExisting: [],
    storageClass: 'standard',
    clusterName: '',
    cache: '25%', // Value of the --cache flag of `cockroach start`
    maxSqlMemory: '25%', // Value of the --max-sql-memory flag of `cockroach start`
    // Kubernetes container resources, e.g. '3.5' CPU and '14Gi' memory. Not set if empty.
    cpuRequest: '',
    memoryRequest: '',
    cpuLimit: '',
    memoryLimit: '',
    env: {}, // Additional environment variables, e.g. { GOGC: '80', GOMAXPROCS: '2' }
    enableLivenessProbe: true, // If false, the liveness probe always succeeds
    enableReadinessProbe: true, // If false, the readiness probe always succeeds
  },
  yugabyte: {
    image: error 'must specify yugabyte db image',
    storageClass: 'standard',
    masterNodeIPs: [],
    tserverNodeIPs: [],
    masterAddresses: ["yb-master-0.yb-masters.${NAMESPACE}.svc.cluster.local:7100", "yb-master-1.yb-masters.${NAMESPACE}.svc.cluster.local:7100", "yb-master-2.yb-masters.${NAMESPACE}.svc.cluster.local:7100"],
    master: {
      rpc_bind_addresses: "${HOSTNAME}.yb-masters.${NAMESPACE}.svc.cluster.local",
      server_broadcast_addresses: "${HOSTNAME}.yb-masters.${NAMESPACE}.svc.cluster.local:7100",
    },
    tserver: {
      rpc_bind_addresses: "${HOSTNAME}.yb-tservers.${NAMESPACE}.svc.cluster.local",
      server_broadcast_addresses: "${HOSTNAME}.yb-tservers.${NAMESPACE}.svc.cluster.local:9100",
    },
    fix_27367_issue: false,
    light_resources: false,
    placement: {
      cloud: error 'must specify placement cloud',
      region: error 'must specify placement region',
      zone: error 'must specify placement zone',
    },
  },
  raft: {
    // The DSS nodes deployed by this release: {endpoint, ip}
    nodes: error 'must supply the raft nodes of this instance',
    clusterID: error 'must supply the raft cluster ID',
    // Secret with the mutual TLS material of the Raft listeners
    tlsSecret: error 'must supply the name of the raft mutual TLS secret',
    automaticBootstrap: false,
    automaticBootstrapNodes: [],
    storage: {
      size: '100Gi',
      storageClass: '',
    },
  },
  PSP: {
    roleRef: '',
    roleBinding: false,
  },
  backend: {
    ipName: error 'must supply ip name', // For AWS, use the elastic ip allocation id.
    port: 8080,
    image: error 'must specify image',
    imagePullPolicy: '',
    prof_grpc_name: '',
    pubKeys: [''],
    jwksEndpoint: '',
    jwksKeyIds: [],
    jwksRefreshInterval: '',
    jwksKeyTtl: '',
    hostname: error 'must specify hostname',
    publicEndpoint: '',
    dumpRequests: false,
    idleTimeout: '',
    certName: if $.cloud_provider == "aws" then error 'must specify certName for AWS cloud provider', # Only used by AWS
    sslPolicy: '', # SSL Policy Name. Only used by Google Cloud.
    preSharedCert: '', # Pre-shared certificate name. Only used by Google Cloud.
    // Kubernetes container resources, e.g. '0.5' CPU and '2Gi' memory. Not set if empty.
    cpuRequest: '',
    memoryRequest: '',
    cpuLimit: '',
    memoryLimit: '',
    env: {}, // Additional environment variables, e.g. { GOGC: '80', GOMEMLIMIT: '1800MiB' }
  },
  alert: {
    enable: false,
    smtp: {
      host: error 'must specify smtp hostname',
      email: error 'must specify source email',
      password: error 'must specify source email password',
      dest: error 'must specify destination email',
    },
  },
  prometheus: {
    image: 'prom/prometheus:v3.16.0@sha256:e04987641b57704f408e31f6373ba4138ecf27cb4a165d24aabb6c38fddd0f06',
    expose_external: false,
    IP: '',  // This is the static external ip address for promethus ingress, leaving blank means your cloud provider will assign an ephemeral IP
    retention: '15d',
    storage_size: '100Gi',
    storageClass: 'standard',
    scrape_interval: '5s',
    evaluation_interval: '5s',
    custom_rules: [],  // An array of Prometheus recording rules, each of which is an object with "record" and "expr" properties.
    custom_args: [], // An array of strings to pass as commandline arguments to Prometheus.
  },
  schema_manager: {
    enable: false, // NB: Automatically enabled if should_init is set to true.
    image: error 'must specify image',
    desired_rid_db_version: '4.1.0',
    desired_scd_db_version: '3.4.1',
    desired_aux_db_version: '1.1.0',
  },
  evict: {
    scd: {
      enable_cron: false,
      schedule: "",
      ttl: "2688h",
      timeout: "",
      limit: 0,
      batch_size: 0,
      operational_intents: true,
      subscriptions: true,
    },
    rid: {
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
  image_pull_secret: '',
  subnet: if $.cloud_provider == "aws" then error 'must specify subnet for AWS cloud provider', // For AWS, subnet of the elastic ips
}
