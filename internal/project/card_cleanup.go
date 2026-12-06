package project

import "encoding/json"

type CardCleanupFile struct {
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
	Title    string `json:"title"`
	Bytes    int64  `json:"byte_size"`
	Kind     string `json:"media_kind"`
	Status   string `json:"status"`
	Reason   string `json:"reason"`
}
type CardCleanup struct {
	RequestID         string            `json:"request_id"`
	DeletedCards      []string          `json:"deleted_card_ids"`
	ChangedCards      []json.RawMessage `json:"changed_cards"`
	Files             []CardCleanupFile `json:"files"`
	Detached          []json.RawMessage `json:"detached_documents"`
	PendingReferences int               `json:"pending_reference_updates"`
}
type CardCleanupSummary struct {
	RequestID  string `json:"request_id"`
	Deleted    int    `json:"deleted_count"`
	Files      int    `json:"pending_files"`
	References int    `json:"pending_reference_updates"`
}
