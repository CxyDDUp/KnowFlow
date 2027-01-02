#!/bin/sh
# One fresh development cluster. Never target the user's active context.
set -eu
mkdir -p bin
export KUBECONFIG="$PWD/bin/kubeconfig"
if ! kind get clusters | grep -qx knowflow; then
  kind create cluster --name knowflow --wait 180s --kubeconfig "$KUBECONFIG"
fi
kind export kubeconfig --name knowflow --kubeconfig "$KUBECONFIG"
test "$(kubectl config current-context)" = kind-knowflow
./deploy/init.sh
./deploy/kind/load.sh knowflow:m27 mysql:8.4 redis:8-alpine apache/kafka:4.2.0
kubectl create namespace knowflow --dry-run=client -o yaml | kubectl apply -f -
kubectl config set-context --current --namespace knowflow
umask 077
sed -n '/^MYSQL_.*PASSWORD=/p' .local/compose.env > .local/kind-data
sed -n '/^KNOWFLOW_ADMIN_TOKEN=/p;s/^MYSQL_PASSWORD=\(.*\)$/KNOWFLOW_MYSQL_DSN=knowflow:\1@tcp(mysql:3306)\/knowflow/p' .local/compose.env > .local/kind-app
for section in app data; do
  kubectl create secret generic "$section" --from-env-file=".local/kind-$section" --dry-run=client -o yaml | kubectl apply -f -
done
kubectl create secret generic signing --from-file=jwt=.local/jwt.pem --dry-run=client -o yaml | kubectl apply -f -
kubectl apply -f deploy/kind/storage.yaml
for service in mysql redis kafka; do kubectl rollout status "deployment/$service" --timeout=180s; done
kubectl exec deploy/kafka -- /opt/kafka/bin/kafka-topics.sh --bootstrap-server kafka:9092 --create --if-not-exists --topic knowflow.reactions --partitions 3 --replication-factor 1
job=migrate-$(date +%s)
cat <<MANIFEST | kubectl apply -f -
apiVersion: batch/v1
kind: Job
metadata: {name: $job}
spec:
  backoffLimit: 1
  template:
    spec:
      restartPolicy: Never
      containers:
        - name: migrate
          image: knowflow:m27
          imagePullPolicy: Never
          command: [/app/migrate]
          envFrom: [{secretRef: {name: app}}]
MANIFEST
kubectl wait --for=condition=complete "job/$job" --timeout=100s
kubectl apply -f deploy/kind/workloads.yaml
for service in api reactions; do kubectl rollout status "deployment/$service" --timeout=120s; done
