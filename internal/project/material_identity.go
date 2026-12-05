package project

type AssetCardLink struct {
	AssetID string   `json:"asset_id"`
	CardIDs []string `json:"card_ids"`
}
type AssetCardLinks struct {
	Items []AssetCardLink `json:"items"`
}
