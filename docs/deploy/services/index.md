# Deploying DSS services

## Prerequisites

Before beginning services deployment:

- Deploy appropriate [infrastructure](../infrastructure/index.md) (Kubernetes cluster is available)
- Complete appropriate [pooling configuration](../../coordinate/index.md)
- Download & install the following tools to your workstation:
    - [Install kubectl](https://kubernetes.io/docs/tasks/tools/install-kubectl/) to
      interact with kubernetes
        - Confirm successful installation with `kubectl version --client` (should
          succeed from any working directory).
        - Note that kubectl can alternatively be installed via the Google Cloud SDK
        `gcloud` shell if using Google Cloud.
    - [Install tanka](https://tanka.dev/install)
        - On Linux, after downloading the binary per instructions, run
          `sudo chmod +x /usr/local/bin/tk`
        - Confirm successful installation with `tk --version`
    - [Install Docker](https://docs.docker.com/get-docker/).
        - Confirm successful installation with `docker --version`

## Services deployment

This section describes how to deploy services for a DSS instance once the
prerequisites have been satisfied.

Depending on [infrastructure deployment](../infrastructure/index.md) method, deploy services:

- [After using terraform for infrastructure deployment](./after-terraform.md)
  (including the local Minikube deployment with Terraform)
- [To a local Minikube cluster without Terraform](./to-minikube.md)

Then, deploy any necessary [support services](./support.md).
