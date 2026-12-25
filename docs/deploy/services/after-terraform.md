# Deploying services onto terraformed infrastructure

Before following these instructions, ensure that a suitable docker image
[has been built and is available in an appropriate location](../../reference/docker-images.md#docker-images).

## Deployment of the DSS services

Upon successful completion of [infrastructure deployment](../infrastructure/index.md) with terraform, a new
folder in [workspace](https://github.com/interuss/dss/tree/master/build/workspace) will have been
created for the cluster. The new workspace name corresponds to the cluster context. The cluster
context can be retrieved by running `terraform output` in your infrastructure  folder (e.g.,
/deploy/infrastructure/personal/terraform-aws-dss-dev,
/deploy/infrastructure/personal/terraform-google-dss-dev or, for a local
deployment, /deploy/infrastructure/personal/terraform-minikube-dss).

It contains scripts to operate the cluster and setup the services.

1. Go to the new workspace `/build/workspace/${cluster_context}`.
2. Run `./get-credentials.sh` to login to kubernetes. You can now access the cluster with `kubectl`.
3. Deploy the services to kubernetes.

    === "Tanka"
        1. Go to the tanka workspace in `/deploy/services/tanka/workspace/${cluster_context}`.
        1. Run `tk apply .`.

    === "Helm"
        1. Go to `/deploy/services/helm-charts/dss`.
        1. Run `helm dep update --kube-context=${cluster_context}`.
        1. Run `helm install --kube-context=${cluster_context} --namespace=${kubernetes_namespace} -f /build/workspace/${cluster_context}/helm_values.yml dss .`.

4. Wait for services to initialize:
    - On AWS, load balancers and certificates are created by Kubernetes Operators. Therefore, it may take few minutes (~5min) to get the services up and running and generate the certificate. To track this progress, go to the following pages and check that:
        - On the [EKS page](https://eu-west-1.console.aws.amazon.com/eks/home), the status of the kubernetes cluster should be `Active`.
        - On the [EC2 page](https://eu-west-1.console.aws.amazon.com/ec2/home#LoadBalancers:), the load balancers (1 for the gateway, 1 per cockroach nodes) are in the state `Active`.
    - On Google Cloud, the highest-latency operation is provisioning of the HTTPS certificate which generally takes 10-45 minutes. To track this progress:
        - Go to the "Services & Ingress" left-side tab from the Kubernetes Engine page.
        - Click on the https-ingress item (filter by just the cluster of interest if you have multiple clusters in your project).
        - Under the "Ingress" section for Details, click on the link corresponding with "Load balancer".
        - Under Frontend for Details, the Certificate column for HTTPS protocol will have an icon next to it which will change to a green checkmark when provisioning is complete.
        - Click on the certificate link to see provisioning progress.
        - If everything indicates OK and you still receive a cipher mismatch error message when attempting to visit /healthy, wait an additional 5 minutes before attempting to troubleshoot further.
    - On Minikube, no external load balancer or certificate is provisioned: the services are ready as soon as the pods report `Running`.  Track them with `kubectl --context ${cluster_context} get pods --namespace $NAMESPACE`.
5. Verify that basic services are functioning:
    - On AWS and Google Cloud, navigate to https://your-gateway-domain.example.com/healthy.
    - On Minikube (self-contained deployment), the gateway service has no external IP: port-forward it and navigate to [http://127.0.0.1:8080/healthy](http://127.0.0.1:8080/healthy):
        ```
        kubectl --context ${cluster_context} --namespace $NAMESPACE port-forward svc/gateway 8080:80          # Tanka
        kubectl --context ${cluster_context} --namespace $NAMESPACE port-forward svc/dss-dss-gateway 8080:80  # Helm
        ```

## Next steps

Proceed to [support services](./support.md) to set up any permanent or recurring operations necessary to achieve requirements.

To change the configuration of the deployed DSS instance later, see [Modifying a deployment](../../operations/modifying-deployment.md).
