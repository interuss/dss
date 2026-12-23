local base = import 'base.libsonnet';
local dashboard = import 'dashboard.libsonnet';

local dashboardConfig = {
  apiVersion: 1,
  providers: [
    {
      name: 'default',
      orgId: 1,
      folder: '',
      folderUid: '',
      type: 'file',
      options: {
        path: '/var/lib/grafana/dashboards',
      },
      allowUiUpdates: true,
    },
  ],
};

local datasourcePrometheus(metadata) = {
  apiVersion: 1,
  datasources: [
    {
      access: 'proxy',
      editable: true,
      name: 'prometheus',
      orgId: 1,
      type: 'prometheus',
      url: 'https://prometheus-service.' + metadata.namespace + '.svc:9090',
      version: 1,
      jsonData: {
        tlsAuth: true,
        tlsAuthWithCACert: true,
        serverName: 'prometheus',
      },
      secureJsonData: {
        tlsCACert: '$__file{/certs/ca.crt}',
        tlsClientCert: '$__file{/certs/client.grafana.crt}',
        tlsClientKey: '$__file{/certs/client.grafana.key}',
      },
    },
  ],
};

local alertingConfig(metadata) = {
  apiVersion: 1,
  contactPoints: [
    {
      orgId: 1,
      name: 'alertmanager',
      receivers: [
        {
          uid: 'alertmanager',
          type: 'prometheus-alertmanager',
          settings: {
            url: 'http://alertmanager-service.' + metadata.namespace + '.svc:9093',
          },
        },
      ],
    },
  ],
  policies: [
    {
      orgId: 1,
      receiver: 'alertmanager',
    },
  ],
};

{
  all(metadata) : {
    configMap: base.ConfigMap(metadata, 'grafana-datasources') {
      data: {
        'prometheus.yaml': std.manifestYamlDoc(datasourcePrometheus(metadata)),
      },
    },
    configMap2: base.ConfigMap(metadata, 'grafana-dash-provisioning') {
      data: {
        'dashboards.yaml': std.manifestYamlDoc(dashboardConfig)
      },
    },
    grafDashboards: dashboard.all(metadata).config,
    alertingConfig: base.ConfigMap(metadata, 'grafana-alerting-provisioning') {
      data: if metadata.alert.enable == true then {
        'alerting.yaml': std.manifestYamlDoc(alertingConfig(metadata)),
      } else {},
    },

    deployment: base.Deployment(metadata, 'grafana') {
      spec+: {
        replicas: 1,
        selector+: {
          matchLabels+: {
            app: 'grafana',
          },
        },
        template+: {
          metadata+: {
            annotations+: {
              "checksum/datasource": std.native('sha256')(std.manifestJson(datasourcePrometheus(metadata))),
              "checksum/dashboardConfig": std.native('sha256')(std.manifestJson(dashboardConfig)),
              "checksum/dashboard": std.native('sha256')(std.manifestJson(dashboard.all(metadata).config)),
              "checksum/alertingConfig": if metadata.alert.enable == true then std.native('sha256')(std.manifestJson(alertingConfig(metadata))) else "",
            },
          },
          spec: {
            automountServiceAccountToken: false,
            containers: [
              {
                name: 'grafana',
                image: 'grafana/grafana:13.4.0-ubuntu-slim@sha256:a407164a8b74c003eb78b3fd861c6a267fb802b704a4b628493ce4513ae792c1',
                ports: [
                  {
                    name: 'grafana',
                    containerPort: 3000,
                  },
                ],
                resources: {
                  limits: {
                    memory: '2Gi',
                    cpu: '1000m',
                  },
                  requests: {
                    memory: '1Gi',
                    cpu: '500m',
                  },
                },
                volumeMounts: [
                  {
                    mountPath: '/var/lib/grafana',
                    name: 'grafana-storage',
                  },
                  {
                    mountPath: '/etc/grafana/provisioning/datasources',
                    name: 'grafana-datasources',
                    readOnly: false,
                  },
                  {
                    mountPath: '/etc/grafana/provisioning/dashboards',
                    name: 'grafana-dash-provisioning',
                    readOnly: false,
                  },
                  {
                    mountPath: '/etc/grafana/provisioning/alerting',
                    name: 'grafana-alerting-provisioning',
                    readOnly: false,
                  },
                  {
                    mountPath: '/certs/',
                    name: 'grafana-certs',
                  },
                ] + dashboard.all(metadata).mount,
              },
            ],
            volumes: [
              {
                name: 'grafana-storage',
                emptyDir: {},
              },
              {
                name: 'grafana-datasources',
                configMap: {
                  defaultMode: 420,
                  name: 'grafana-datasources',
                },
              },
              {
                name: 'grafana-dash-provisioning',
                configMap: {
                  defaultMode: 420,
                  name: 'grafana-dash-provisioning',
                },
              },
              {
                name: 'grafana-alerting-provisioning',
                configMap: {
                  defaultMode: 420,
                  name: 'grafana-alerting-provisioning',
                },
              },
              {
                name: 'grafana-certs',
                secret: {
                    secretName: 'monitoring.grafana.certs',
                    defaultMode: 420,
                },
              },
            ] + dashboard.all(metadata).volumes,
          },
        },
      },
    },
    service: base.Service(metadata, 'grafana') {
      app:: 'grafana',
      port:: 3000,
      enable_monitoring:: true,
    },
  },
}
