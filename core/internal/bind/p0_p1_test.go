package bind

import (
	"encoding/json"
	"testing"
)

func TestP1InterfaceInfoReportsDefaultJSON(t *testing.T) {
	var info InterfaceInfo
	if err := json.Unmarshal([]byte(`{"name":"Ethernet","index":12,"default":true}`), &info); err != nil {
		t.Fatalf("Unmarshal(interface) = %v", err)
	}
	raw, err := json.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		t.Fatal(err)
	}
	value, ok := obj["default"].(bool)
	if !ok || !value {
		t.Fatalf("marshaled interface = %s, want default=true", raw)
	}
}

func TestP1ListInterfacesIncludesDefaultFlag(t *testing.T) {
	interfaces, err := ListInterfaces()
	if err != nil {
		t.Fatalf("ListInterfaces() = %v", err)
	}
	defaultCount := 0
	for _, info := range interfaces {
		raw, err := json.Marshal(info)
		if err != nil {
			t.Fatal(err)
		}
		var obj map[string]any
		if err := json.Unmarshal(raw, &obj); err != nil {
			t.Fatal(err)
		}
		value, ok := obj["default"].(bool)
		if !ok {
			t.Fatalf("interface %q JSON is missing default field: %s", info.Name, raw)
		}
		if value {
			defaultCount++
		}
	}
	if defaultCount > 1 {
		t.Fatalf("%d interfaces marked default, want at most 1", defaultCount)
	}
}

func TestP1DefaultInterfaceFlagMatchesBestInterface(t *testing.T) {
	best := defaultInterfaceIndex()
	interfaces, err := ListInterfaces()
	if err != nil {
		t.Fatalf("ListInterfaces() = %v", err)
	}
	matched := 0
	for _, info := range interfaces {
		want := best > 0 && info.Index == best
		if info.Default != want {
			t.Fatalf("interface %q (index %d) Default=%v, want %v (best=%d)",
				info.Name, info.Index, info.Default, want, best)
		}
		if info.Default {
			matched++
		}
	}
	if best > 0 && matched != 1 {
		t.Fatalf("best index %d matched %d interfaces, want 1", best, matched)
	}
}
