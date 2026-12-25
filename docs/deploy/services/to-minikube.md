# Deployment of DSS services to Minikube

This page describes the manual deployment, without Terraform.  If you deployed
the [Minikube infrastructure with Terraform](../infrastructure/minikube.md),
follow [Deploying services onto terraformed infrastructure](./after-terraform.md) instead.

## Upload or update local image

Should you want to run the local docker image that you [built](../../reference/docker-images.md#docker-images), run the following commands to upload / update your image

1. `minikube image -p dss-local-cluster load interuss-local/dss`

In the helm charts, use `docker.io/interuss-local/dss:latest` as image and be sure to set the `imagePullPolicy` to `Never`.

## Deployment

You can now deploy the DSS services using Helm or Tanka. See the repository `/deploy/services` for more information.

=== "Helm"
    Minikube specific settings:

    * Use the `global.cloudProvider` setting with the value `minikube` and deploy the charts on the `dss-local-cluster` kubernetes context.

=== "Tanka"
    An example configuration is provided in the repository: `/deploy/services/tanka/examples/minikube`

---

To access the service, first run a tunnel to expose the cluster's LoadBalancer services and keep it running:

1. `minikube tunnel -p dss-local-cluster`

Then find the external IP using the `kubectl get services dss-dss-gateway` (Helm) or `kubectl get services gateway` (Tanka) command. The port 80, without HTTPs is used.

## Next steps

[Decommission the Minikube instance](../../decommission/minikube.md) when it is no longer needed.
