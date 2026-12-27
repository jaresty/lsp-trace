package graphprovenance

import (
	acquisition "lsp-trace/internal/acquisition"
)

type SupplyReceiptV2 struct {
	RequestID   string             `json:"request_id"`
	Status      string             `json:"status"`
	Observation acquisition.Supply `json:"observation"`
	Receipt     *Receipt           `json:"receipt"`
}
