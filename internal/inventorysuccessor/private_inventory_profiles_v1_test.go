package inventorysuccessor

import (
	"fmt"
	"reflect"
	"testing"

	"lsp-trace/sessionruntime"
)

// Fixed baseline values, not quotes recomputed through the implementation under
// test. These are logical accounting declarations, not execution permission.
func TestInventoryProfilesV1_Values(t *testing.T) {
	t.Run("Native", func(t *testing.T) {
		want := InventoryNativeProfileV1{
			Schema:       "lsp-trace.inventory-native-boundary-profile.v1",
			Limits:       sessionruntime.PrivateDiscoveryLimits{SourceBytes: 16777232, RequestBytes: 33554432, ResponseBytes: 16777216, WireBytes: 50331648, RetainedBytes: 536870912, Work: 4294967296, Messages: 256, Requests: 128, FrameBytes: 1048576, HeaderBytes: 8192},
			Child:        [14]uint64{20401095168, 20535312896, 268730368, 73728, 20535312896, 128, 256, 24696095232, 15000000000, 98688, 33554432, 16777216, 50331648, 570425344},
			Bootstrap:    [14]uint64{6815744, 342491136, 1703936, 20484, 342491136, 0, 0, 6897664, 0, 81928, 0, 0, 0, 212992},
			Allocation:   [14]uint64{20407910912, 20877804032, 270434304, 94212, 20877804032, 128, 256, 24702992896, 15000000000, 180616, 33554432, 16777216, 50331648, 570638336},
			ControlBytes: 28344320,
		}
		if got := NewInventoryNativeProfileV1(); got != want {
			t.Fatalf("native constructor values changed: got %+v; want %+v", got, want)
		}
	})
	t.Run("Selected", func(t *testing.T) {
		want := InventorySelectedProfileV1{
			Schema:       "lsp-trace.inventory-selected-profile.v1",
			Child:        [14]uint64{275761733632, 277020024832, 95518720, 295334, 276365713408, 0, 0, 275991741702, 46000000000, 459175, 0, 0, 0, 134283264},
			Bootstrap:    [14]uint64{6815744, 208273408, 1703936, 12292, 208273408, 0, 0, 6864896, 0, 49160, 0, 0, 0, 212992},
			Allocation:   [14]uint64{275768549376, 277228298240, 97222656, 307626, 276573986816, 0, 0, 275998606598, 46000000000, 508335, 0, 0, 0, 134496256},
			ControlBytes: 17858560, AdmissionBytes: 8388608, ParentLimit: 93356032,
		}
		if got := NewInventorySelectedProfileV1(); got != want {
			t.Fatalf("selected constructor values changed: got %+v; want %+v", got, want)
		}
	})
}

func TestInventoryProfilesV1_Canonical(t *testing.T) {
	t.Run("Native", func(t *testing.T) {
		if !NewInventoryNativeProfileV1().Valid() {
			t.Fatal("native canonical profile rejected")
		}
	})
	t.Run("Selected", func(t *testing.T) {
		if !NewInventorySelectedProfileV1().Valid() {
			t.Fatal("selected canonical profile rejected")
		}
	})
}

func TestInventoryProfilesV1_RejectChanges(t *testing.T) {
	for _, tc := range []struct {
		name    string
		profile any
		valid   func(any) bool
	}{
		{"Native", NewInventoryNativeProfileV1(), func(p any) bool { return p.(InventoryNativeProfileV1).Valid() }},
		{"Selected", NewInventorySelectedProfileV1(), func(p any) bool { return p.(InventorySelectedProfileV1).Valid() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			original := reflect.ValueOf(tc.profile)
			var visit func(reflect.Value, []int, string)
			visit = func(v reflect.Value, path []int, name string) {
				switch v.Kind() {
				case reflect.Struct, reflect.Array:
					n := v.Len
					if v.Kind() == reflect.Struct {
						n = v.NumField
					}
					for i := 0; i < n(); i++ {
						child, label := v.Index, fmt.Sprintf("%s[%d]", name, i)
						if v.Kind() == reflect.Struct {
							child, label = v.Field, name+"."+v.Type().Field(i).Name
						}
						visit(child(i), append(append([]int(nil), path...), i), label)
					}
				case reflect.String, reflect.Uint64:
					var replacements []any
					if v.Kind() == reflect.String {
						replacements = []any{"", v.String() + "-changed"}
					} else {
						u := v.Uint()
						replacements = []any{uint64(0), ^uint64(0)}
						if u > 0 {
							replacements = append(replacements, u-1)
						}
						if u < ^uint64(0) {
							replacements = append(replacements, u+1)
						}
					}
					for _, replacement := range replacements {
						if reflect.DeepEqual(replacement, v.Interface()) {
							continue
						}
						t.Run(fmt.Sprintf("%s/%v", name, replacement), func(t *testing.T) {
							copy := reflect.New(original.Type()).Elem()
							copy.Set(original)
							leaf := copy
							for _, i := range path {
								if leaf.Kind() == reflect.Struct {
									leaf = leaf.Field(i)
								} else {
									leaf = leaf.Index(i)
								}
							}
							leaf.Set(reflect.ValueOf(replacement))
							if tc.valid(copy.Interface()) {
								t.Fatal("noncanonical profile accepted")
							}
						})
					}
				default:
					t.Fatalf("uncovered profile field %s: %s", name, v.Kind())
				}
			}
			visit(original, nil, tc.name)
		})
	}
}
