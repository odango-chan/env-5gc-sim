package v1alpha1

import _ "embed"

// SchemaLock is the canonical S0-generated schema profile lock embedded into the owner process.
//
//go:embed schema.lock.json
var SchemaLock []byte
