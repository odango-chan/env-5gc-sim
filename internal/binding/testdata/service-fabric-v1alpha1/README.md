# Service Fabric C3 consumer fixture snapshot

These files are consumer test snapshots copied from the canonical owner fixtures in:

`odango-chan/ca-service-fabric`

Owner contract:

```text
apiVersion      = connectionagent.io/v1alpha1
contractVersion = service-fabric.v1alpha1
profileRef      = pfcp-semantic-v1
```

They are **not** a second schema authority. The canonical JSON Schema/OpenAPI remains in
`ca-service-fabric/schemas/v1alpha1`.

Snapshot purpose:

- prove that env-5gc-sim can decode the owner C3 delivery contract;
- prove Environment/world generation mapping and scheduler fence checks;
- prove ACK replay identity;
- detect consumer breakage when the owner fixture is intentionally refreshed.

The snapshot must be refreshed only together with the pinned owner commit/profile identity
recorded by the consumer test.
