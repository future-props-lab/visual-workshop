// Package contracts embeds this provider's public structural declarations.
package contracts

import (
	_ "embed"
	"encoding/json"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/contract"
	"sync"
)

//go:embed reads-schema.json
var readSchema []byte
var reads = sync.OnceValues(func() (*contract.Bundle, error) { return contract.New(readSchema) })

//go:embed canvas-schema.json
var canvasSchema []byte
var canvas = sync.OnceValues(func() (*contract.Bundle, error) { return contract.New(canvasSchema) })

func Canvas(raw json.RawMessage) (json.RawMessage, error) {
	bundle, err := canvas()
	if err != nil {
		return nil, err
	}
	return bundle.Project("VisualCanvasDocumentPutIn", raw)
}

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
