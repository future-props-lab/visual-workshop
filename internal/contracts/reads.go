// Package contracts embeds this provider's public structural declarations.
package contracts

import (
	_ "embed"
	"encoding/json"
	"github.com/future-props-lab/fpl-kit/contract"
	"sync"
)

//go:embed reads-schema.json
var readSchema []byte
var reads = sync.OnceValues(func() (*contract.Bundle, error) { return contract.New(readSchema) })

func Read(name string, value any) (json.RawMessage, error) {
	bundle, err := reads()
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return bundle.Project(name, raw)
}
