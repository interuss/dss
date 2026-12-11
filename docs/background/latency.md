# Latency

## Introduction

Inter-node latency limits both the response time and the throughput of a DSS pool.

All DSS instances of a pool share a single, strongly consistent datastore (CockroachDB, YugabyteDB or the Raft store). A write is acknowledged only once a quorum of nodes has agreed on it, so every write pays at least one round-trip between nodes. A single API call, especially with SQL datastores, can trigger several such operations, and their round-trips add up. Under contention, this effect is multiplied, since transactions have to be restarted.

## Experiment

The results come from the [latency sweep](https://github.com/interuss/monitoring/blob/main/monitoring/benchmarker/configurations/interuss/latency/latency_sweep.jsonnet) configuration of the benchmarker. It runs on a machine identical to the [release validation test machine](https://github.com/interuss/dss/blob/master/release/README.md#4-test-machine) (AWS EC2 `m5.2xlarge` in `us-east-2`, Debian 13), against a local pool of 3 USSs with 1 node each, started with `make start-locally` and running DSS `v0.25.0` for CockroachDB, and a build of `master` (7f42a9cf) for the Raft store (to include unreleased improvements made since v0.25.0).

netem adds a one-way delay of 0, 5, 10, 20, 30 or 50 ms between USSs, for an inter-USS RTT of 0 to 100 ms. There is no delay inside a USS, no loss and no jitter, so that latency is the only variable.

Three workloads are measured:

- `ISA` creates and deletes F3411 ISAs, without subscription.
- `ISA + 1 subscription` does the same with one F3411 subscription covering the ISAs.
- `SCD` plans F3548 flights with one shared subscription.

For each latency, workload and DSS instance, the benchmarker increases the number of flight planners until throughput is no longer stable, up to 400. It records the peak throughput in flights/s, and the p50 and p95 latency of the key query (ISA or operational intent creation) at the lowest load.

The benchmarker is capped at 400 flight planners due to the capacity of the test machine.

400 flight planners give 53 flights/s in ISA and about 8 flights/s in SCD, which is the ceiling of the experiment.

Results at 0 ms RTT are not reliable, for the same reason, and are left out of the analysis.

## Results with CockroachDB

### Throughput and latency vs RTT

This graph shows, for each workload and DSS instance, the peak throughput and the p50 and p95 latency of the key query at the lowest load, as a function of the inter-USS RTT.

![CockroachDB: peak throughput and latency at lowest load vs inter-USS RTT](../assets/latency_crdb_by_latency.png)
/// caption
CockroachDB: peak throughput and latency at lowest load vs inter-USS RTT
///

ISA peak throughput stays at the ceiling of the experiment up to 10 or 20 ms of RTT on most instances, then falls to 19 flights/s or less at 100 ms. The curves are noisy (due to lease placement), and some runs drop much lower, down to 3 flights/s on DSS 2 at 100 ms. Latency at lowest load grows linearly with RTT, and p95 stays close to p50.

Without subscription, an ISA creation costs about 1.5 RTTs on DSS 1, whose node holds the lease of the table, and about 5.5 RTTs on the two other instances. With one subscription, all three instances reach about 7 RTTs.

SCD peak throughput goes from 1.65 to 2.85 flights/s at 10 ms down to 0.3 to 0.9 flights/s at 100 ms. Latency at lowest load reaches 1.45 to 1.55 s at 100 ms, except on DSS 2 where that run gave 0.3 s.

### Throughput and latency vs load

These graphs show, for each workload, DSS instance and RTT, the throughput and the mean latency of the key query as a function of the number of flight planners.

![CockroachDB: throughput vs flight planners](../assets/latency_crdb_throughput_by_users.png)
/// caption
CockroachDB: throughput vs flight planners
///

![CockroachDB: mean latency of the key query vs flight planners](../assets/latency_crdb_latency_by_users.png)
/// caption
CockroachDB: mean latency of the key query vs flight planners
///

At 10 and 20 ms of RTT, ISA throughput mostly follows the ceiling of the experiment up to 400 flight planners. From 40 ms, the latency of the key query climbs towards the 6 s timeout well before 400 flight planners, and ISA throughput levels off between 3 and 42 flights/s depending on the instance and the RTT. SCD throughput follows the same line at every RTT, and the runs stop earlier as RTT grows.

### Summary

With CockroachDB, an ISA creation costs about 1.5 RTTs on the instance holding the lease and 5.5 to 7 RTTs on the others. From 40 ms of RTT, ISA throughput stays well below the ceiling of the experiment, and SCD peak throughput is under 0.9 flights/s at 100 ms.

## Results with the Raft store

### Throughput and latency vs RTT

This graph shows, for each workload and DSS instance, the peak throughput and the p50 and p95 latency of the key query at the lowest load, as a function of the inter-USS RTT.

![Raft store: peak throughput and latency at lowest load vs inter-USS RTT](../assets/latency_raft_by_latency.png)
/// caption
Raft store: peak throughput and latency at lowest load vs inter-USS RTT
///

With or without subscription, ISA throughput reaches the ceiling of the experiment at every RTT from 10 to 100 ms.

Latency at lowest load is 1.5 RTTs plus about 5 ms on DSS 1, and 2.5 RTTs plus about 5 ms on DSS 2 and 3, for all workloads. At 100 ms of RTT, this gives 155 and 255 ms. Here too, p95 stays close to p50.

SCD peak throughput stays at about 7 to 8 flights/s at every RTT from 10 to 100 ms, reached at 400 flight planners, the highest load of the experiment.

### Throughput and latency vs load

These graphs show, for each workload, DSS instance and RTT, the throughput and the mean latency of the key query as a function of the number of flight planners.

![Raft store: throughput vs flight planners](../assets/latency_raft_throughput_by_users.png)
/// caption
Raft store: throughput vs flight planners
///

![Raft store: mean latency of the key query vs flight planners](../assets/latency_raft_latency_by_users.png)
/// caption
Raft store: mean latency of the key query vs flight planners
///

In ISA, latency and throughput do not change with load and are the same at every RTT. In SCD, the latency of the key query rises beyond 250 flight planners, by up to 55 ms at 100 ms of RTT, and throughput at 100 ms of RTT is slightly lower from 328 flight planners.

### Summary

With the Raft store, a query costs 1.5 to 2.5 RTTs, regardless of load. Throughput stays at the ceiling of the experiment in ISA and at about 7 to 8 flights/s in SCD, at every RTT from 10 to 100 ms.

## Summary

p50 latency of the key query at lowest load, in ms, median of the 3 DSS instances:

| Inter-USS RTT (ms) | CRDB ISA | CRDB SCD | Raft ISA | Raft SCD |
| ------------------ | -------- | -------- | -------- | -------- |
| 10                 | 65       | 240      | 30       | 30       |
| 20                 | 100      | 390      | 55       | 55       |
| 40                 | 230      | 655      | 105      | 105      |
| 60                 | 350      | 890      | 155      | 155      |
| 100                | 560      | 1450     | 255      | 255      |

## Latency vs redundancy

Every read or write pays the latency between nodes, so the nodes of a pool should be as close to each other as possible.

Redundancy pulls the other way. Nodes in a single rack all go down with its power or network, and only nodes far apart survive a region-wide or country-wide issue. Participants of a pool should agree on the failures to survive, then choose the closest locations that still cover them.

## Conclusion

Keep inter-node latency as low as administrative constraints allow.

The Raft store is much less sensitive to latency than CockroachDB: an ISA creation costs 1.5 to 2.5 RTTs against about 5.5 to 7 with CockroachDB away from the leaseholder.
