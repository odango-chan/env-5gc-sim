# env-5gc-sim component release

The GitHub Actions `Component Release` workflow builds and publishes native Linux amd64 and Windows amd64 archives for `v*` tags. Before creating a release tag, merge the release closeout changes to `main` and confirm the owner verification workflow passes on that exact commit. The tag target is the release source SHA.

The workflow runs the contract, package-boundary, embedded-contract, Go test, vet, race, config, formatting, and real-process gates. Linux and Windows runners build their native binaries and run `contract-info`, `check-config`, and the checked-in YAML process smoke. After publishing, both native runner types download the published archive, verify its SHA-256, and rerun the process smoke using the config inside the archive.

The archives contain the executable, `README.md`, the canonical example at `configs/examples/local-topology-v1.yaml`, and `SOURCE_COMMIT`. The adjacent `.sha256` file covers the archive. Release assets are reference-simulator distributions; they do not claim production 5GC or Open5GS conformance.

For `v0.1.0`, use the exact approved `main` commit after the closeout issue is complete. Do not create the tag from a work branch or from a local tree with uncommitted changes.
