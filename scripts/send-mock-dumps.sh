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
RED='\033[0;31m'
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
    local restart_count=$8
    local rapid_growth=${9:-false}  # Optional: rapid growth flag
    local growth_rate=${10:-null}   # Optional: growth rate (%/s)

    local filename="heap-${namespace}-${pod}-$(date +%Y%m%d-%H%M%S)-${memory_pct}pct.pb.gz"
    create_mock_dump "$filename"

    # Build metadata JSON
    local growth_rate_json="null"
    if [ "$growth_rate" != "null" ]; then
        growth_rate_json="$growth_rate"
    fi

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
    "rapid_growth": $rapid_growth,
    "growth_rate": $growth_rate_json,
    "node_name": "node-$(shuf -i 1-5 -n 1)",
    "git_commit": "$(openssl rand -hex 20)",
    "git_branch": "main",
    "app_version": "v1.$(shuf -i 0-20 -n 1).0"
}
EOF
)

    if [ "$rapid_growth" = "true" ]; then
        echo -e "${YELLOW}→${NC} Uploading $filename (${memory_pct}% memory) ${RED}🚨 RAPID +${growth_rate}%/s${NC}"
    else
        echo -e "${YELLOW}→${NC} Uploading $filename (${memory_pct}% memory)"
    fi

    curl -s -X POST "$DUMPSERVER_URL/api/upload" \
        -F "metadata=$metadata" \
        -F "file=@$TEMP_DIR/$filename" \
        > /dev/null

    echo -e "${GREEN}✓${NC} Uploaded successfully"
    sleep 0.2  # Small delay to vary timestamps
}

echo -e "${BLUE}Creating mock dumps for 'default' namespace...${NC}"

# Default namespace - myapp pods with memory leak (gradually increasing, then rapid spike)
echo "Pod myapp-abc123 - Restart 0 (memory climbing to OOM):"
for i in {1..5}; do
    memory_pct=$((55 + i * 5))
    send_dump "default" "myapp-abc123" "myapp" "app" \
        $memory_pct $((memory_pct * 10485760)) 1073741824 0
done

# Rapid growth near OOM
echo -e "${RED}🚨 Rapid memory growth detected!${NC}"
for i in {6..8}; do
    memory_pct=$((55 + i * 5))
    growth_rate=$(echo "scale=1; 5.5 + $i * 0.8" | bc)
    send_dump "default" "myapp-abc123" "myapp" "app" \
        $memory_pct $((memory_pct * 10485760)) 1073741824 0 true $growth_rate
done

# Simulate OOM and pod restart
echo ""
echo -e "${YELLOW}💥 OOM Kill - Pod restarted!${NC}"
sleep 2

# After restart - memory starts low again and climbs
echo ""
echo -e "${BLUE}Pod myapp-abc123 - Restart 1 (memory climbing again)...${NC}"
for i in {1..4}; do
    memory_pct=$((50 + i * 6))
    send_dump "default" "myapp-abc123" "myapp" "app" \
        $memory_pct $((memory_pct * 10485760)) 1073741824 1
done

# Rapid growth again near OOM
echo -e "${RED}🚨 Rapid memory growth detected!${NC}"
for i in {5..6}; do
    memory_pct=$((50 + i * 6))
    growth_rate=$(echo "scale=1; 6.2 + $i * 0.5" | bc)
    send_dump "default" "myapp-abc123" "myapp" "app" \
        $memory_pct $((memory_pct * 10485760)) 1073741824 1 true $growth_rate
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
for i in {1..3}; do
    memory_pct=$((68 + i * 5))
    send_dump "production" "worker-def456" "worker" "worker" \
        $memory_pct $((memory_pct * 20971520)) 2147483648 0
done

# Rapid spike before OOM
echo -e "${RED}🚨 Rapid memory growth detected!${NC}"
for i in {4..5}; do
    memory_pct=$((68 + i * 5))
    growth_rate=$(echo "scale=1; 7.5 + $i * 1.2" | bc)
    send_dump "production" "worker-def456" "worker" "worker" \
        $memory_pct $((memory_pct * 20971520)) 2147483648 0 true $growth_rate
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

# Create extreme rapid growth scenario
echo ""
echo -e "${BLUE}Creating extreme rapid growth scenario...${NC}"
echo -e "${RED}Pod cache-service experiencing memory spike!${NC}"

# Normal monitoring
send_dump "production" "cache-service-xyz" "cache-service" "redis" \
    72 1546188226 2147483648 0

# Sudden rapid growth spike (simulates cache explosion or memory leak trigger)
echo -e "${RED}🚨 EXTREME rapid growth!${NC}"
send_dump "production" "cache-service-xyz" "cache-service" "redis" \
    85 1825361100 2147483648 0 true 12.5

send_dump "production" "cache-service-xyz" "cache-service" "redis" \
    92 1975684915 2147483648 0 true 14.8

send_dump "production" "cache-service-xyz" "cache-service" "redis" \
    97 2083150888 2147483648 0 true 18.2

echo ""
echo -e "${GREEN}✓ Successfully uploaded mock dumps!${NC}"
echo ""
echo -e "${BLUE}Summary:${NC}"
echo "  - Default namespace:"
echo "    • myapp-abc123: 20 dumps across 3 restarts (0 → 1 → 2)"
echo "      - Restart 0: 8 dumps (5 normal + ${RED}3 rapid growth${NC})"
echo "      - Restart 1: 6 dumps (4 normal + ${RED}2 rapid growth${NC})"
echo "      - Restart 2: 4 dumps (normal growth)"
echo ""
echo "  - Production namespace:"
echo "    • worker-def456: 8 dumps across 2 restarts (0 → 1)"
echo "      - Restart 0: 5 dumps (3 normal + ${RED}2 rapid growth${NC})"
echo "      - Restart 1: 3 dumps (normal)"
echo "    • api-ghi789: 5 dumps (stable, no restarts)"
echo "    • cache-service-xyz: 4 dumps (1 normal + ${RED}3 EXTREME rapid${NC})"
echo ""
echo "  - Staging namespace: 3 dumps (test pods)"
echo "  - High memory OOM scenarios: 3 dumps"
echo ""
echo -e "${YELLOW}Total: ~44 dumps with realistic restart boundaries${NC}"
echo -e "${RED}Includes 10 rapid growth dumps to test adaptive capture!${NC}"
echo ""
echo -e "${BLUE}View them at: ${DUMPSERVER_URL}${NC}"
echo -e "${BLUE}Enable 'Group by Pod' to see restart boundaries!${NC}"
echo -e "${RED}Look for 🚨 RAPID badges in the Memory % column!${NC}"
