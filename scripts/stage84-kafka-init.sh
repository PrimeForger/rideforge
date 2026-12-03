#!/bin/sh
set -eu
for topic in ride.events ride.events.dlq match.events; do
  rpk topic create "$topic" -p 2 -r 1 -X brokers=redpanda:9092 ||
    rpk topic describe "$topic" -X brokers=redpanda:9092
done
