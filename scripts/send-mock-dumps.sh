#!/bin/bash
set -e

# Configuration
DUMPSERVER_URL="${DUMPSERVER_URL:-http://localhost:8888}"
TEMP_DIR=$(mktemp -d)
trap "rm -rf $TEMP_DIR" EXIT

# Colors
GREEN='\033[0;32m'
BLUE='\033[0;34m'
YELLOW='\033[1;33m'
NC='\033[0m'

echo -e "${BLUE}Sending mock dumps to ${DUMPSERVER_URL}${NC}"
echo ""

# Function to create a mock heap dump file
create_mock_dump() {
    local filename=$1
    # Create a simple gzipped file that looks like heap dump data
    echo "Mock heap dump data - $(date)" | gzip > "$TEMP_DIR/$filename"
}

# Function to send a dump
send_dump() {
    local namespace=$1
    local pod=$2
    local deployment=$3
    local container=$4
    local memory_pct=$5
    local memory_usage=$6
    local memory_limit=$7
    local restart_count=$8  # NEW: restart count parameter

    local filename="heap-${namespace}-${pod}-$(date +%Y%m%d-%H%M%S)-${memory_pct}pct.pb.gz"
    create_mock_dump "$filename"

    local metadata=$(cat <<EOF
{
    "namespace": "$namespace",
    "pod_name": "$pod",
    "deployment_name": "$deployment",
    "container_name": "$container",
    "memory_percent": $memory_pct,
    "memory_usage_bytes": $memory_usage,
    "memory_limit_bytes": $memory_limit,
    "restart_count": $restart_count,
    "node_name": "node-$(shuf -i 1-5 -n 1)",
    "git_commit": "$(openssl rand -hex 20)",
    "git_branch": "main",
    "app_version": "v1.$(shuf -i 0-20 -n 1).0"
}
EOF
)

    echo -e "${YELLOW}→${NC} Uploading $filename (${memory_pct}% memory)"

    curl -s -X POST "$DUMPSERVER_URL/api/upload" \
        -F "metadata=$metadata" \
        -F "file=@$TEMP_DIR/$filename" \
        > /dev/null

    echo -e "${GREEN}✓${NC} Uploaded successfully"
    sleep 0.2  # Small delay to vary timestamps
}

echo -e "${BLUE}Creating mock dumps for 'default' namespace...${NC}"

# Default namespace - myapp pods with memory leak (gradually increasing)
echo "Pod myapp-abc123 - Restart 0 (memory climbing to OOM):"
for i in {1..8}; do
    memory_pct=$((55 + i * 5))
    send_dump "default" "myapp-abc123" "myapp" "app" \
        $memory_pct $((memory_pct * 10485760)) 1073741824 0
done

# Simulate OOM and pod restart
echo ""
echo -e "${YELLOW}💥 OOM Kill - Pod restarted!${NC}"
sleep 2

# After restart - memory starts low again and climbs
echo ""
echo -e "${BLUE}Pod myapp-abc123 - Restart 1 (memory climbing again)...${NC}"
for i in {1..6}; do
    memory_pct=$((50 + i * 6))
    send_dump "default" "myapp-abc123" "myapp" "app" \
        $memory_pct $((memory_pct * 10485760)) 1073741824 1
done

# Another restart cycle
echo ""
echo -e "${YELLOW}💥 OOM Kill - Pod restarted again!${NC}"
sleep 2

echo ""
echo -e "${BLUE}Pod myapp-abc123 - Restart 2 (current restart)...${NC}"
for i in {1..4}; do
    memory_pct=$((52 + i * 7))
    send_dump "default" "myapp-abc123" "myapp" "app" \
        $memory_pct $((memory_pct * 10485760)) 1073741824 2
done

echo ""
echo -e "${BLUE}Creating mock dumps for 'production' namespace...${NC}"

# Production namespace - worker pods with restart
echo "Pod worker-def456 - Restart 0:"
for i in {1..5}; do
    memory_pct=$((68 + i * 5))
    send_dump "production" "worker-def456" "worker" "worker" \
        $memory_pct $((memory_pct * 20971520)) 2147483648 0
done

echo ""
echo -e "${YELLOW}💥 OOM Kill - worker-def456 restarted!${NC}"
sleep 2

echo ""
echo -e "${BLUE}Pod worker-def456 - Restart 1 (current)...${NC}"
for i in {1..3}; do
    memory_pct=$((65 + i * 8))
    send_dump "production" "worker-def456" "worker" "worker" \
        $memory_pct $((memory_pct * 20971520)) 2147483648 1
done

# Production namespace - api pods (no restarts, stable)
echo ""
echo "Pod api-ghi789 - Stable (no restarts):"
for i in {1..5}; do
    memory_pct=$((70 + i * 3))
    send_dump "production" "api-ghi789" "api" "server" \
        $memory_pct $((memory_pct * 10485760)) 1073741824 0
done

echo ""
echo -e "${BLUE}Creating mock dumps for 'staging' namespace...${NC}"

# Staging namespace - test pods with high memory
for i in {1..3}; do
    memory_pct=$((85 + i * 2))
    send_dump "staging" "test-jkl012" "test" "test-runner" \
        $memory_pct $((memory_pct * 5242880)) 536870912 0
done

# Create some very high memory dumps to trigger OOM-like scenarios
echo ""
echo -e "${BLUE}Creating high-memory dumps (OOM scenarios)...${NC}"

send_dump "default" "myapp-xyz999" "myapp" "app" \
    94 1006632960 1073741824 0

send_dump "production" "worker-high-mem" "worker" "worker" \
    96 2061584302 2147483648 0

send_dump "staging" "test-oom" "test" "test-runner" \
    98 526385152 536870912 0

echo ""
echo -e "${GREEN}✓ Successfully uploaded mock dumps!${NC}"
echo ""
echo -e "${BLUE}Summary:${NC}"
echo "  - Default namespace:"
echo "    • myapp-abc123: 18 dumps across 3 restarts (0 → 1 → 2)"
echo "      - Restart 0: 8 dumps (55-95%)"
echo "      - Restart 1: 6 dumps (56-86%)"
echo "      - Restart 2: 4 dumps (59-80%)"
echo ""
echo "  - Production namespace:"
echo "    • worker-def456: 8 dumps across 2 restarts (0 → 1)"
echo "      - Restart 0: 5 dumps (73-93%)"
echo "      - Restart 1: 3 dumps (73-89%)"
echo "    • api-ghi789: 5 dumps (stable, no restarts)"
echo ""
echo "  - Staging namespace: 3 dumps (test pods)"
echo "  - High memory OOM scenarios: 3 dumps"
echo ""
echo -e "${YELLOW}Total: ~37 dumps with realistic restart boundaries${NC}"
echo ""
echo -e "${BLUE}View them at: ${DUMPSERVER_URL}${NC}"
echo -e "${BLUE}Enable 'Group by Pod' to see restart boundaries!${NC}"
