# Deploy support services

In addition to the main services constituting a DSS instance, this page describes the permanent or recurring operations necessary to achieve requirements.

## Required: database cleanup

Without cleanup, expired entities accumulate and degrade performance over time, so a DSS instance is not fully deployed until its cleanup runs.

=== "CockroachDB"
    1. Check that the cleanup jobs exist: `kubectl --context ${cluster_context} get cronjobs`.
       `dss-rid-evict` is listed by default; `dss-scd-evict` is listed only if SCD eviction was enabled.
    1. If your pool agreed on other TTLs or schedules, or to enable SCD eviction, set the `evict_*` variables as described in
       [automated regular cleanup](../../operations/cleanup.md#automated-regular-cleanup-via-kubernetes-cronjob),
       then apply them with [Modifying a deployment](../../operations/modifying-deployment.md).

=== "YugabyteDB"
    1. Check that the cleanup jobs exist: `kubectl --context ${cluster_context} get cronjobs`.
       `dss-rid-evict` is listed by default; `dss-scd-evict` is listed only if SCD eviction was enabled.
    1. If your pool agreed on other TTLs or schedules, or to enable SCD eviction, set the `evict_*` variables as described in
       [automated regular cleanup](../../operations/cleanup.md#automated-regular-cleanup-via-kubernetes-cronjob),
       then apply them with [Modifying a deployment](../../operations/modifying-deployment.md).

=== "Raft"
    Nothing to deploy: the core-service nodes run the cleanup, enabled by default for both Raft groups.
    To check or change its settings, see [cleanup with the Raft store](../../operations/cleanup.md#raft-store).

## Recommended

* [Monitor metrics](../../operations/monitoring.md) of your DSS instance.
* Track the availability of your DSS instance using [health checks](../../operations/healthchecks.md).

## Next steps

Proceed to [verification](../verification/index.md) to ensure the new DSS deployment is working properly and fit for purpose.
