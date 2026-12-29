# Raft system tests

These tests check that a cluster of DSS nodes using the raft store behaves as expected when its nodes or their environment change. They run a real cluster in local Docker containers.

The scenarios are written in [Gherkin](https://cucumber.io/docs/gherkin/reference/) and run by [godog](https://github.com/cucumber/godog).

## Running the tests

Docker and Go are required. From the root of the repository:

```shell
make test-raft-system
```

This builds the `interuss-local/dss` and `interuss-local/raft-system-firewall` images, then runs all the scenarios. To run a single feature:

```shell
go test -count=1 -timeout 2h -v ./test/raft_system -feature tls.feature
```

To run a single scenario, use its name with underscores instead of spaces:

```shell
go test -count=1 -v ./test/raft_system -run 'TestRaftSystem/A_new_cluster_elects_a_single_leader'
```

## Structure

| Path                               | Content                                                                                 |
| ---------------------------------- | --------------------------------------------------------------------------------------- |
| [`features/`](features)            | The scenarios, one file per topic.                                                      |
| [`steps/`](steps)                  | The link between each sentence of the scenarios and the Go code.                        |
| [`cluster/`](cluster)              | The actions on the cluster: start the nodes, check their health, find the leaders, etc. |
| [`workload/`](workload)            | The clients writing and reading data through the DSS API of the nodes.                  |
| [`firewall/`](firewall)            | The image cutting and slowing the network between the nodes.                            |
| [`system_test.go`](system_test.go) | The entry point, which runs godog on `features/`.                                       |

## How a scenario runs

1. godog reads the scenario from `features/` and looks for the step matching each of its sentences in `steps/`.
2. `Given a cluster of 3 nodes` starts the containers `raft-system-1` to `raft-system-3` on the `raft-system` Docker network, then bootstraps the Raft groups (`aux`, `rid` and `scd`) with `dssctl raft bootstrap`.
3. The next steps act on the cluster or check it, by running commands such as `dssctl` or `curl` in the containers.
4. The containers and the network are removed at the end of the scenario, whether it passed or not.

Each scenario gets its own cluster, and scenarios run one after the other. If a run is interrupted, the next one removes the cluster it left behind.

## Adding a scenario

1. Write it in the file of its topic in `features/`, reusing the existing sentences where possible.
2. Register each new sentence in `steps/`. A step only calls `cluster/` or `workload/`, it holds no logic.
3. Implement the new actions and checks in `cluster/` or `workload/`.

A sentence without a matching step fails the test.
