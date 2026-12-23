# Upcoming Release Notes

## About & Process

This file aggregates the changes and updates that will be included in the next release notes.

Its goal is to facilitate the process of writing release notes, as well as making it easier to use this repository from its `master` branch.

Pull requests that introduce major changes, especially breaking changes to configurations, or otherwise important new features, should update this file
with the details necessary for users to migrate and fully use any added functionality.

At the time of release, the content below the horizontal line in this file will be copied to the release notes and deleted from this file.

### Template & Examples

The release notes should contain at least the following sections:

#### Mandatory migration tasks

* This version requires a database schema update. The migration is backward compatible with DSS `vX.Y.Z`.
  * For Tanka, in main.jsonnet, update desired_scd_db_version to `x.y.z`.
  * For Helm, upgrading a deployed chart with this new version will automatically migrate the version of the schema to `x.y.z`.
* `/aux/v1/configuration/scd_lock_mode` endpoint has been moved to `/aux/v1/configuration/global_options` (with a new field returned).

#### Optional migration tasks

* [terraform] cockroachdb.image.tag key with the image tag value v21.2.7 should be added to user's values.yaml files since default will be removed
  in a future release.

#### Important information

* Feature X has changed behavior to Y

#### Minimal database schema version

| Schema | CockroachDB | Yugabyte |
| ------ | ----------- | -------- |
| RID    | vX.Y.Z      | vX.Y.Z   |
| SCD    | vX.Y.Z      | vX.Y.Z   |
| AUX    | vX.Y.Z      | vX.Y.Z   |

---

# Release Notes for v0.26.0

## Mandatory migration tasks

* `--accepted_jwt_audiences` is now mandatory.
* SCD: Circle radius/dimension units are now enforced in meters (per the OpenAPI specification).
* [terraform/tanka] Tanka deployments made with Terraform now set `clusterName` to `cluster_name` instead of the Kubernetes context name, as Helm deployments do. On Google Cloud and AWS, this changes the `k8s_cluster` label of Prometheus metrics and the `cluster-metadata` ConfigMap: review the dashboards, alerts and queries that rely on it.
* [helm] dumpRequests is now false by default, to be consistent with the tanka and terraform defaults. If you want to keep the previous behaviour, ensure you set the value to true. This only applies if you used the chart directly; if you used it via terraform, the value was always configured from your terraform settings.

## Optional migration tasks

* The idle timeout of the core-service HTTP server is now configurable (`idle_timeout` in terraform, `dss.conf.idleTimeout` in helm, `backend.idleTimeout` in tanka) and defaults to 90s (previously 30s). It should be greater than the idle timeout of the load balancer in front of the core-service.
  * On Google Cloud, set it to `620s` (backend keepalive timeout of the load balancer: 600s).
  * On AWS, set it to `360s` (idle timeout of the Network Load Balancer TLS listener: 350s).
* [terraform/helm] Helm deployments made with Terraform must be installed in the namespace set by `kubernetes_namespace` (`helm install --namespace`), where the certificates and the Tanka deployments already are. The deployment documentation has been updated accordingly.
* [tanka] Some old resources have been removed; we suggest that you run `tk prune` to clean up resources that are no longer present.

## Important information

* Volumes defined with circles now have the same area limits as volumes defined with polygons (2500 km²).
* Grafana version deployed by Tanka and Helm has been upgraded to version 13.3. Please ensure your custom configuration is compatible.
* [helm] The Grafana chart, which moved to the [grafana-community repository](https://github.com/grafana-community/helm-charts), has been upgraded to version 15.0.0 (previously 10.3.1). The Grafana container now runs with a read-only root filesystem and Helm validates the `grafana` values against the schema of the chart. Please ensure your custom configuration is compatible, see the [upgrade notes of the chart](https://github.com/grafana-community/helm-charts/tree/main/charts/grafana#upgrading).
* SCD: Operational Intents can now be created with any state.
* SCD: Constraints results are now filtered by altitudes
* SCD: Creating or updating a Subscription now requires an outline (polygon or circle) in its extents and returns `400` otherwise (per the OpenAPI specification).
* RID and SCD: requests whose area is too large now return `413` instead of `400` when creating or updating ISAs, Operational Intents and Constraints, and when querying Operational Intents, Constraints and SCD Subscriptions (per the OpenAPI specification).
* Dummy OAuth has moved to the [monitoring repository](https://github.com/interuss/monitoring/tree/main/monitoring/dummy_oauth) and has been removed from this repository. Instead of the `interuss/dummy-oauth` image, run the `interuss/monitoring` image (v0.39.0 or later) with `sh /app/monitoring/dummy_oauth/start.sh`. The API and the default signing key are unchanged; the `-private_key_file` flag is replaced by the `DUMMY_OAUTH_PRIVATE_KEY_FILE` environment variable.
* [helm] The Prometheus chart has been upgraded to version 29.49.0, which deploys Prometheus v3.16.0 (previously v3.8.1). The default scrape configurations of the chart (`prometheus.scrapeConfigs`) are disabled: only the ones defined in `prometheus.serverFiles."prometheus.yml".scrape_configs` are used, as before. Please ensure your custom configuration is compatible.
* RID and SCD: searches and create/update operations that match more than 10000 entries (ISAs, subscriptions, operational intents, constraints) now return 400 instead of using a truncated list ([#1120](https://github.com/interuss/dss/issues/1120)).
* Number of vertices in an operational intent is now limited to OiMaxVertices, per ASTM F3548-21
* SCD: Creating or updating an Operational Intent with `notify_for_constraints` set to true in `new_subscription` now requires the `utm.constraint_processing` scope and returns `403` otherwise (per the OpenAPI specification).

## Minimal database schema version

| Schema | CockroachDB | Yugabyte |
| ------ | ----------- | -------- |
| AUX    |             |          |
| RID    |             |          |
| SCD    |             |          |
