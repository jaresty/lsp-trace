package workspaceacquisition

import ()

type Namespace struct {
	SessionID        string `json:"session_id"`
	Generation       uint64 `json:"generation"`
	PositionEncoding string `json:"position_encoding"`
	CollectionEpoch  string `json:"collection_epoch"`
}

type SourceIdentity struct {
	URI           string `json:"uri"`
	LanguageID    string `json:"language_id"`
	Version       int64  `json:"version"`
	ContentSHA256 string `json:"content_sha256"`
}

type QueryIdentity struct {
	Namespace Namespace      `json:"namespace"`
	Source    SourceIdentity `json:"source"`
	Method    string         `json:"method"`
	Params    []byte         `json:"params"`
}
