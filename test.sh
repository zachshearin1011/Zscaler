#!/bin/bash

# Test script for the transformer service
# Make sure the service is running: docker-compose up

echo "Testing transformer service..."
echo ""

# Test with first dataset
echo "Sending first dataset..."
curl -X POST http://localhost:8080/ \
  -H "Content-Type: application/x-ndjson" \
  --data-binary @initial-dataset-01.ndjson

echo ""
echo ""

# Wait a moment
sleep 2

# Test with second dataset
echo "Sending second dataset..."
curl -X POST http://localhost:8080/ \
  -H "Content-Type: application/x-ndjson" \
  --data-binary @initial-dataset-02.ndjson

echo ""
echo ""
echo "Check the output/ directory for generated CSV files"
