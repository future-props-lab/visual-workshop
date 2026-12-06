package project

type DeletionOriginal struct {
	ID        string `json:"id"`
	Kind      string `json:"media_kind"`
	MIME      string `json:"mime_type"`
	Available bool   `json:"available"`
	URL       string `json:"content_url"`
}
type DeletionUse struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}
type DeletionCard struct {
	Card      map[string]any     `json:"card"`
	InScope   bool               `json:"in_scope"`
	UsedBy    []DeletionUse      `json:"used_by"`
	Originals []DeletionOriginal `json:"originals"`
}
type DeletionImpact struct {
	Revision     int64          `json:"project_revision"`
	Confirmation string         `json:"confirmation"`
	Cards        []DeletionCard `json:"cards"`
}
type DeletionInput struct {
	Confirmation string            `json:"confirmation"`
	DeleteCards  []string          `json:"delete_card_ids"`
	Replacements map[string]string `json:"main_card_replacements"`
}
