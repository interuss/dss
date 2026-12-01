# Deploy support services

In addition to the main services constituting a DSS instance, this page describes the permanent or recurring operations necessary to achieve requirements.

## Required: database cleanup

Without cleanup, expired entities accumulate and degrade performance over time, so a DSS instance is not fully deployed until its cleanup runs. See [Database cleanup](../../operations/cleanup.md).

## Recommended

* [Monitor metrics](../../operations/monitoring.md) of your DSS instance.
* Track the availability of your DSS instance using [health checks](../../operations/healthchecks.md).

## Next steps

Proceed to [verification](../verification/index.md) to ensure the new DSS deployment is working properly and fit for purpose.
