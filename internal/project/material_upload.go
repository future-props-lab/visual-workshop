package project

import "io"

// MaterialUpload borrows one bounded original. Identity and fresh authorization
// come from the application, independently of these user-selected fields.
type MaterialUpload struct {
	RequestID, Filename, MIME, CategoryID, Group string
	Expected                                     int64
	X, Y                                         float64
	Source                                       io.ReaderAt
	ByteSize                                     int64
}
type MaterialUploadStatus struct {
	RequestID string  `json:"request_id"`
	State     string  `json:"state"`
	Canvas    *Canvas `json:"canvas,omitempty"`
}
