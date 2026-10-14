env-5gc-sim v0.1.0

env-5gc-sim is a deterministic reference simulator for 5GC domain state and
network function behavior. It is not a production 5GC network function and
does not claim full Open5GS conformance.

Contents
--------
env-5gc-sim                 Native executable (env-5gc-sim.exe on Windows)
configs/local-topology-v1.yaml  Operator configuration example
SOURCE_COMMIT              Exact source commit packaged in this archive

Quick start
-----------
Run the simulator with the included YAML configuration:

  env-5gc-sim serve --config configs/local-topology-v1.yaml

Validate the configuration without starting listeners:

  env-5gc-sim check-config --config configs/local-topology-v1.yaml

The process exposes separate Provider HTTP and Control HTTP surfaces and
SMF/UPF PFCP/UDP endpoints. The configured N4 path can use transparent
ca-service-fabric forwarding and Network Observation. The included loopback
configuration exercises the simulator directly.

The simulator owns deterministic reference 5GC domain state and NF behavior.
Runtime owns execution outcomes and reconciliation. Service Fabric owns
simulated packet delivery and Network Observation. This release does not
implement N11, N2, or N3 and makes no production-network or conformance claim.
