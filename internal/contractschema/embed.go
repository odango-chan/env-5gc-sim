package contractschema

import _ "embed"

// These generated copies let the owner process embed canonical contract assets
// without making a public Go package from the schemas directory. The contract
// gate verifies byte equality with schemas/v1alpha1.
//
//go:embed assets/schema.lock.json
var SchemaLock []byte

//go:embed assets/provider.openapi.yaml
var ProviderOpenAPI []byte

//go:embed assets/control.openapi.yaml
var ControlOpenAPI []byte
