package remote_control

import (
	"fmt"
	"sync"
	"testing"

	"github.com/godbus/dbus/v5"
)

func newTestProperties(value any) *properties {
	return &properties{
		m: map[string]map[string]*property{
			"iface": {
				"Metadata": {value: value, writable: true},
			},
		},
	}
}

// A Variant returned before a Set must keep the old map: D-Bus encodes replies
// after the properties lock is released, so Set must not mutate a published
// map in place.
func TestPropertiesSetDoesNotMutatePublishedMap(t *testing.T) {
	p := newTestProperties(map[string]any{"xesam:title": "first"})

	got, dbusErr := p.Get("iface", "Metadata")
	if dbusErr != nil {
		t.Fatalf("Get() error = %v", dbusErr)
	}
	all, dbusErr := p.GetAll("iface")
	if dbusErr != nil {
		t.Fatalf("GetAll() error = %v", dbusErr)
	}

	if dbusErr := p.Set("iface", "Metadata", dbus.MakeVariant(map[string]any{"xesam:title": "second"})); dbusErr != nil {
		t.Fatalf("Set() error = %v", dbusErr)
	}

	if title := got.Value().(map[string]any)["xesam:title"]; title != "first" {
		t.Fatalf("previous Get snapshot title = %v, want first", title)
	}
	if title := all["Metadata"].Value().(map[string]any)["xesam:title"]; title != "first" {
		t.Fatalf("previous GetAll snapshot title = %v, want first", title)
	}
}

func TestPropertiesConcurrentGetSet(t *testing.T) {
	p := newTestProperties(map[string]any{"xesam:title": "initial"})

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := range 200 {
			_ = p.Set("iface", "Metadata", dbus.MakeVariant(map[string]any{
				"xesam:title":  fmt.Sprintf("track-%d", i),
				"xesam:artist": []string{"artist"},
			}))
		}
	}()
	go func() {
		defer wg.Done()
		for range 200 {
			v, dbusErr := p.Get("iface", "Metadata")
			if dbusErr != nil {
				t.Errorf("Get() error = %v", dbusErr)
				return
			}
			for range v.Value().(map[string]any) {
			}
			all, dbusErr := p.GetAll("iface")
			if dbusErr != nil {
				t.Errorf("GetAll() error = %v", dbusErr)
				return
			}
			for range all["Metadata"].Value().(map[string]any) {
			}
		}
	}()
	wg.Wait()
}
