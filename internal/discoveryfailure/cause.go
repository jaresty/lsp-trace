package discoveryfailure

import (
	json "encoding/json"
	errors "errors"
)

type Cause string

const (
	// Unknown is omitted in retained records, preserving legacy canonical bytes.
	Unknown            Cause = ""
	Canceled           Cause = "CONTEXT_CANCELED"
	Deadline           Cause = "DEADLINE_EXCEEDED"
	RPCServer          Cause = "RPC_SERVER_ERROR"
	SessionUnavailable Cause = "SESSION_UNAVAILABLE"
	SessionCrashed     Cause = "SESSION_CRASHED"
	EnclosureBudget    Cause = "ENCLOSURE_BUDGET"
	InvalidResponse    Cause = "INVALID_RESPONSE"
)

func (c Cause) Valid() bool {
	switch c {
	case Unknown, Canceled, Deadline, RPCServer, SessionUnavailable, SessionCrashed, EnclosureBudget, InvalidResponse:
		return true
	}
	return false
}

func (c Cause) MarshalJSON() ([]byte, error) {
	if !c.Valid() {
		return nil, errors.New("invalid prepare failure cause")
	}
	if c == Unknown {
		return json.Marshal("UNKNOWN")
	}
	return json.Marshal(string(c))
}

func (c *Cause) UnmarshalJSON(raw []byte) error {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return errors.New("invalid prepare failure cause")
	}
	v := Cause(s)
	if s == "UNKNOWN" {
		v = Unknown
	} else if v == Unknown {
		return errors.New("invalid prepare failure cause")
	}
	if !v.Valid() {
		return errors.New("invalid prepare failure cause")
	}
	*c = v
	return nil
}
