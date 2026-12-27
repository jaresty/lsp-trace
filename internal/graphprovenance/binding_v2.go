package graphprovenance

import ()

// BindingV2 separates URI attribution from coordinate usability. A readable
// receipt never upgrades an invalid coordinate anchor. V1 Binding stays frozen.
type BindingV2 struct {
	Pointer      string   `json:"pointer"`
	URI          string   `json:"uri"`
	Attribution  string   `json:"attribution"`
	AnchorStatus string   `json:"anchor_status"`
	ReceiptIDs   []string `json:"receipt_ids"`
}
