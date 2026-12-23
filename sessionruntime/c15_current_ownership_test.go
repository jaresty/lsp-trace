package sessionruntime

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// This is a current expected contract, not a projection of a historical census.
// Its independent expected rows are checked against actual source resolution
// and the native-acquisition C17 behavioral custody matrix.
type privateC15CurrentOwnership struct {
	Mapping privateB4C15OperationMapping `json:"mapping"`
}

func readPrivateC15CurrentOwnership(t *testing.T) privateC15CurrentOwnership {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "c15-current", "ownership.json"))
	if err != nil {
		t.Fatal(err)
	}
	var contract privateC15CurrentOwnership
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&contract); err != nil {
		t.Fatal(err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		t.Fatal("extra current contract data", err)
	}
	mapping := contract.Mapping
	if mapping.Counts.Owner != 13 || mapping.Counts.Alias != 7 || mapping.Counts.Copy != 21 || mapping.Counts.Total != 41 || len(mapping.Rows) != 41 {
		t.Fatal("current ownership contract counts", mapping.Counts)
	}
	return contract
}

func currentPrivateB4C15Mapping(t *testing.T) privateB4C15OperationMapping {
	t.Helper()
	return readPrivateC15CurrentOwnership(t).Mapping
}
