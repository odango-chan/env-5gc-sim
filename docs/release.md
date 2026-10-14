# env-5gc-sim component release

The `Component Release` workflow runs for `v*` tag pushes and can be dispatched manually with an existing tag. Both paths check out the tag itself and require that its commit is the exact current `main` commit before building. The release source must already have passed Owner Verify on that commit.

The workflow runs module consistency, contract, package-boundary, embedded-contract, Go test, vet, race, config, formatting, and real-process gates. Linux and Windows runners natively build and run their executable, validate the checked-in YAML configuration, and exercise the process. The workflow publishes the downloaded-asset checksums and reruns checksum validation plus process smoke from each downloaded platform archive.

The release assets are:

- `env-5gc-sim_v<version>_linux_amd64.tar.gz`
- `env-5gc-sim_v<version>_windows_amd64.zip`
- `SHA256SUMS`, covering both archives

Each archive has a top-level `env-5gc-sim/` directory containing the native executable, `configs/local-topology-v1.yaml`, `README.txt`, and `SOURCE_COMMIT`. Individual `.sha256` sidecars are also published. The release notes describe the deterministic reference-simulator scope, single process, Provider/Control split, C2/C6 APIs, PFCP/UDP N4 topology, YAML configuration, Managed Node Drain, F01/F02/F03 qualification, and unsupported production/Open5GS/N11/N2/N3 claims.

Do not create the release tag from a work branch or from a local tree with uncommitted changes. Keep the tag on the exact verified `main` commit. Historical acceptance artifacts are immutable and are not rewritten for release packaging.
