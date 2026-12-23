package rivercontent

import (
	_ "embed"
	"encoding/json"
	"sync"
)

//go:embed legacy/objects-9d70c09.v1.json
var objectHistory []byte

// PreRegistryObjects is immutable shipped recovery data, deliberately not
// sourced from the registry on disk. Never use it for new gameplay.
var PreRegistryObjects = sync.OnceValue(func() *ObjectDocument {
	var d ObjectDocument
	if err := json.Unmarshal(objectHistory, &d); err != nil {
		panic(err)
	}
	return &d
})
