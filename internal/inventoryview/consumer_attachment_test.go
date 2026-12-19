package inventoryview

import (
	"reflect"
	"testing"
)

func TestConsumerAttachmentAdvertisement(t *testing.T) {
	p := file(t, fixture())
	for _, view := range []string{"symbol", "source"} {
		result := run(t, p, view, "a")
		navigation := obj(result["navigation"])
		got := obj(navigation["inventory_consumer"])
		want := []any{"lsp-trace", "census", "durable", "inventory-consumer", p, "a", "--store", "STORE", "--snapshot", result["snapshot"]}
		if !reflect.DeepEqual(got["argv"], want) || navigation["inventory_context"] == nil {
			t.Fatalf("consumer and legacy discovery must coexist: %#v", navigation)
		}
	}
}
