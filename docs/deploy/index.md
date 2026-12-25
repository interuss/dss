# Deployment of a DSS instance

An operational DSS deployment requires a specific architecture to be compliant with [standards requirements](https://github.com/interuss/dss?tab=readme-ov-file#standards-and-regulations) and meet performance expectations as described in [architecture background](../background/architecture.md).
This section describes the deployment procedures recommended by InterUSS to achieve this compliance and meet these expectations.

The deployment of a DSS instance involves four stages:

1. Provisioning the required cloud resources, in particular a Kubernetes cluster: [**Infrastructure**](./infrastructure/index.md).

1. Coordinating with other pool members (if any):  [**Pooling**](../coordinate/index.md).

1. Deploying the DSS applications under the form of Kubernetes resources: [**Services**](./services/index.md).

1. Verifying the deployment was completed successfully and is fit for purpose: [**Verification**](./verification/index.md).

```mermaid
flowchart
    Start --> Infrastructure --> Services --> Verification --> DeployedInstance
    Start --> Pooling --> Services

    Start(Start)
    Infrastructure["<b>Infrastructure</b><br>(VMs, Kubernetes cluster, IP addresses, DNS resolution, etc)"]
    Pooling["<b>Pooling</b><br>(Coordinating with other DSS instances in the pool)"]
    Services["<b>Services</b><br>(Deployment of jobs to Kubernetes cluster)"]
    Verification["<b>Verification</b><br>(Verifying deployment was successful)"]
    DeployedInstance["Deployed DSS instance"]

    click Infrastructure "./infrastructure" "Go to infrastructure overview"
    click Pooling "../coordinate" "Go to pooling overview"
    click Services "./services" "Go to services overview"
    click Verification "./verification" "Go to verification overview"
```

## Deployment Checklist

This checklist outlines the major decisions and steps required to deploy a non-local (e.g. production, qualification) DSS instance.

### Preparation

* [ ] Decide on the datastore you will use (CockroachDB, YugabyteDB or the experimental Raft store). All participants in a DSS Pool must use the same datastore, so plan accordingly.
* [ ] Decide how and where you will deploy [the infrastructure](./infrastructure/index.md) of your DSS instances:
    * This repository provides Terraform configurations for [Amazon Web Services (EKS)](infrastructure/aws.md) and [Google Cloud (GKE)](infrastructure/google.md) to deploy a Kubernetes cluster (the infrastructure into which the Services will be deployed).
    * Latency between the DSS instances of a pool strongly affects its performance: review [latency](../background/latency.md) and choose locations with the other participants of your DSS pool.
* [ ] Decide how and where you will deploy [the services](./services/index.md) of your DSS instances:
    * This repository provides [Tanka](https://github.com/interuss/dss/blob/master/deploy/services/tanka/) files and [Helm Charts](https://github.com/interuss/dss/blob/master/deploy/services/helm-charts/dss) to be used to deploy Services into a Kubernetes cluster. Terraform will automatically generate these configurations if needed.
* [ ] Prepare sufficient resources for the services.
    * In particular, review the [CockroachDB recommendations](https://www.cockroachlabs.com/docs/v24.1/recommended-production-settings#cloud-specific-recommendations) and [YugabyteDB recommendations](https://docs.yugabyte.com/stable/deploy/checklist/#public-clouds); the datastore will consume the majority of the resources.
    * With the experimental Raft store, the DSS node itself holds the data of the pool in memory and on its own persistent volume (`raft_storage_size` in the terraform variables), so it needs the resources otherwise given to the database. We recommend 16GB of RAM, 100 GB of disk space and 4 vCPUs per node.
    * Example sizing is also described in [sizing](../background/sizing.md).

### Deployment

* [ ] Deploy the [infrastructure](./infrastructure/index.md) by following the guides based on your previous infrastructure choice.
* [ ] Define the [pool](../coordinate/index.md) in which your DSS will operate.
* [ ] Deploy the [services](./services/index.md) by following the guides based on your previous services choice.
* [ ] [Verify](./verification/index.md) the DSS instance was deployed successfully and is fit for purpose.

### Operations

Once a DSS instance is deployed, its owner will need to [operate it](../operations/index.md) appropriately to meet requirements.

* [ ] Identify [operational procedures](../operations/index.md) that may be needed while operating the DSS instance.
* [ ] Ensure operating personnel are trained on all applicable operational procedures that may be needed.
* [ ] Ensure operating personnel know how to [modify the deployment](../operations/modifying-deployment.md).
