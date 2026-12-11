package generationinput

import (
	_ "embed"
	"encoding/json"
	"math/big"
	"sync"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/contract"
)

//go:embed batch-schema.json
var batchSchema []byte
var batchDeclaration = sync.OnceValues(func() (*contract.Bundle, error) { return contract.New(batchSchema) })

// NormalizeBatch follows the Source batch DTO and then its explicit image DTO
// construction. Defaults on this boundary become explicit image request fields,
// just as GenerationIntake.create_batch supplies every named image argument.
func NormalizeBatch(raw json.RawMessage) (task json.RawMessage, count int, output string, err error) {
	m, err := decode(raw)
	if err != nil {
		return nil, 0, "", err
	}
	// Pydantic Literal[4,9] accepts equal JSON numeric values, not "4" or bool.
	n, ok := m["grid_size"].(json.Number)
	if !ok {
		return nil, 0, "", invalid()
	}
	r, ok := new(big.Rat).SetString(string(n))
	if !ok {
		return nil, 0, "", invalid()
	}
	if r.Cmp(big.NewRat(4, 1)) == 0 {
		count = 4
	} else if r.Cmp(big.NewRat(9, 1)) == 0 {
		count = 9
	} else {
		return nil, 0, "", invalid()
	}
	m["grid_size"] = count
	if err := typedFields(m, "image"); err != nil {
		return nil, 0, "", err
	}
	bundle, err := batchDeclaration()
	if err != nil {
		return nil, 0, "", err
	}
	candidate, err := json.Marshal(m)
	if err != nil {
		return nil, 0, "", err
	}
	normalized, err := bundle.NormalizePython("ImageGenerationBatchCreateIn", candidate)
	if err != nil {
		return nil, 0, "", err
	}
	normalized, err = bundle.Project("ImageGenerationBatchCreateIn", normalized)
	if err != nil {
		return nil, 0, "", err
	}
	m, err = decode(normalized)
	if err != nil {
		return nil, 0, "", err
	}
	arguments := map[string]any{"kind": "image"}
	for _, field := range []string{"model_id", "prompt", "size", "seed", "reference_asset_id", "reference_asset_ids", "omitted_asset_ids", "canvas_node_id", "expected_canvas_revision"} {
		arguments[field] = m[field]
	}
	task, err = json.Marshal(arguments)
	if err != nil {
		return nil, 0, "", err
	}
	if _, err := Normalize(task); err != nil {
		return nil, 0, "", err
	}
	return task, count, stringValue(m, "grid_output"), nil
}
