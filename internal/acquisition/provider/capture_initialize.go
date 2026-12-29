package provider

import (
	"errors"
	"lsp-trace/internal/lsp"
)

func captureInitializationCorrespondence(o lsp.InitializationObservation) error {
	invalid := errors.New("capture: initialization observation contradiction")
	if o.RequestError != "" {
		if len(o.Result) != 0 || o.DecodeError != "" || o.NotificationAttempted || o.NotificationError != "" {
			return invalid
		}
		return nil
	}
	_, decodeErr := lsp.DecodeObservedInitializeResult(o.Result)
	if decodeErr != nil {
		if o.DecodeError == "" || o.NotificationAttempted || o.NotificationError != "" {
			return invalid
		}
		return nil
	}
	if o.DecodeError != "" || !o.NotificationAttempted {
		return invalid
	}
	return nil
}
