#!/bin/bash
set -e

# Colors for output
GREEN='\033[0;32m'
BLUE='\033[0;34m'
NC='\033[0m' # No Color

echo -e "${BLUE}Building dumpserver...${NC}"
go build -o dumpserver ./cmd/dumpserver

echo -e "${BLUE}Setting up data directories...${NC}"
mkdir -p /tmp/dumpserver
mkdir -p /tmp/dumpserver/dumps
mkdir -p /tmp/dumpserver/db

echo -e "${GREEN}Starting dumpserver on http://localhost:8888${NC}"
echo -e "${BLUE}Data directory: /tmp/dumpserver${NC}"
echo ""
echo "Press Ctrl+C to stop"
echo ""

# Run the server
DATA_DIR=/tmp/dumpserver PORT=8888 ./dumpserver
