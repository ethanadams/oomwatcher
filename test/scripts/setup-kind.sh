#!/bin/bash
set -e

CLUSTER_NAME="oomwatcher-test"

echo "Setting up Kind cluster: $CLUSTER_NAME"

# Check if Kind is installed
if ! command -v kind &> /dev/null; then
    echo "Error: Kind is not installed"
    echo "Install with: brew install kind (macOS) or go install sigs.k8s.io/kind@latest"
    exit 1
fi

# Check if cluster already exists
if kind get clusters 2>/dev/null | grep -q "^${CLUSTER_NAME}$"; then
    echo "Cluster $CLUSTER_NAME already exists"
    read -p "Delete and recreate? (y/n) " -n 1 -r
    echo
    if [[ $REPLY =~ ^[Yy]$ ]]; then
        kind delete cluster --name "$CLUSTER_NAME"
    else
        echo "Using existing cluster"
        exit 0
    fi
fi

# Create Kind cluster with config
cat <<EOF | kind create cluster --name "$CLUSTER_NAME" --config=-
kind: Cluster
apiVersion: kind.x-k8s.io/v1alpha4
nodes:
- role: control-plane
- role: worker
- role: worker
EOF

echo "Cluster created successfully!"

# Wait for cluster to be ready
echo "Waiting for cluster to be ready..."
kubectl wait --for=condition=Ready nodes --all --timeout=120s

# Install metrics-server (needed for memory monitoring)
echo "Installing metrics-server..."
kubectl apply -f https://github.com/kubernetes-sigs/metrics-server/releases/latest/download/components.yaml

# Patch metrics-server for Kind (insecure TLS)
kubectl patch deployment metrics-server -n kube-system --type='json' -p='[
  {
    "op": "add",
    "path": "/spec/template/spec/containers/0/args/-",
    "value": "--kubelet-insecure-tls"
  }
]'

echo "Waiting for metrics-server to be ready..."
kubectl wait --for=condition=Available deployment/metrics-server -n kube-system --timeout=120s

echo ""
echo "✓ Kind cluster ready!"
echo "Cluster name: $CLUSTER_NAME"
echo "kubectl context: kind-$CLUSTER_NAME"
echo ""
echo "To use this cluster:"
echo "  kubectl cluster-info --context kind-$CLUSTER_NAME"
echo ""
echo "To delete this cluster:"
echo "  make teardown-e2e"
echo "  or: kind delete cluster --name $CLUSTER_NAME"
