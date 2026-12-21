# Deploy a DSS instance locally on Minikube

This section provides instructions to prepare a local minikube cluster and to
deploy the DSS infrastructure onto it.

Minikube is going to take care of most of the work by spawning a local kubernetes cluster.
The deployment is self-contained: nothing is exposed outside the cluster
(no public IP, no public DNS, no external load balancer).  The datastore nodes
and the DSS services address each other through in-cluster service names, and
you reach the DSS gateway from your workstation with a kubectl port-forward
(see [services deployment](../services/index.md)).

!!! warning
    Only the raft store is supported for the moment


## Getting started

### Prerequisites

In addition to the [general infrastructure prerequisites](./index.md#prerequisites), download & install the following tools to your workstation:

1. Install [minikube](https://minikube.sigs.k8s.io/docs/start/) (First step only).
2. Install [terraform](https://developer.hashicorp.com/terraform/downloads).

### Create a new minikube cluster

1. Run `minikube start -p dss-local-cluster` to create a new cluster.

If needed, you can change the name of the cluster (`dss-local-cluster` in this documentation) as needed. You may also deploy multiple cluster at the same time, using different names.

### Access to the cluster

Minikube provide a UI, should you want to keep track of deployment and/or inspect the cluster. To start it, use the following command:

1. `minikube dashboard -p dss-local-cluster`

You can also use any other tool as needed. You can switch to the cluster's context by using the following command:

1. `kubectl config use-context dss-local-cluster`

### Deployment of the DSS infrastructure

1. Create a new folder in `/deploy/infrastructure/personal/` for the deployment named for example: `terraform-minikube-dss`.
2. From `/deploy/infrastructure/modules/terraform-minikube-dss`, copy `main.tf`, `output.tf`, `variables.gen.tf` and `terraform.dev.example.tfvars` to the infrastructure personal folder.
3. In the infrastructure personal folder (e.g. `/deploy/infrastructure/personal/terraform-minikube-dss`):
    1. Rename `terraform.dev.example.tfvars` to `terraform.tfvars` and adapt it to your configuration (minikube profile name, number of nodes...).
    2. Check that the directory contains the following files:
        1. main.tf
        2. output.tf
        3. terraform.tfvars
        4. variables.gen.tf

    See [TFVARS.gen.md](https://github.com/interuss/dss/blob/master/deploy/infrastructure/modules/terraform-minikube-dss/TFVARS.gen.md) for the full description of the module variables.
4. In the folder, initialize terraform with `terraform init`, check the configuration with `terraform plan`, then deploy with `terraform apply`.

    The deployment generates a workspace in `/build/workspace/dss-local-cluster` (see `terraform output workspace_location`) holding the scripts to operate the cluster, and a Tanka environment in `/deploy/services/tanka/workspace/dss-local-cluster`.

## Next steps

Proceed to [pooling configuration](../../coordinate/index.md).
