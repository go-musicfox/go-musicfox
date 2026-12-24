package remote_control

import (
	"sync"

	"github.com/godbus/dbus/v5"
)

type emitType uint8

const (
	emitFalse emitType = iota
	emitTrue
)

// propertyChange describes a property write received through
// org.freedesktop.DBus.Properties.Set.
type propertyChange struct {
	iface string
	name  string
	value any
}

// property is a single exported D-Bus property. Stored values must be treated
// as immutable: D-Bus replies and PropertiesChanged signals are encoded after
// the properties lock is released, so updates replace the stored value instead
// of mutating it in place.
type property struct {
	value    any
	writable bool
	emit     emitType
	callback func(*propertyChange) *dbus.Error
}

type properties struct {
	conn *dbus.Conn
	path dbus.ObjectPath

	mu sync.RWMutex
	m  map[string]map[string]*property
}

var (
	errIfaceNotFound = dbus.NewError("org.freedesktop.DBus.Properties.Error.InterfaceNotFound", nil)
	errPropNotFound  = dbus.NewError("org.freedesktop.DBus.Properties.Error.PropertyNotFound", nil)
	errReadOnly      = dbus.NewError("org.freedesktop.DBus.Properties.Error.ReadOnly", nil)
	errInvalidArg    = dbus.NewError("org.freedesktop.DBus.Properties.Error.InvalidArg", nil)
)

func exportProperties(conn *dbus.Conn, path dbus.ObjectPath, m map[string]map[string]*property) (*properties, error) {
	p := &properties{conn: conn, path: path, m: m}
	if err := conn.Export(p, path, "org.freedesktop.DBus.Properties"); err != nil {
		return nil, err
	}
	return p, nil
}

// Get implements org.freedesktop.DBus.Properties.Get.
func (p *properties) Get(iface, name string) (dbus.Variant, *dbus.Error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	m, ok := p.m[iface]
	if !ok {
		return dbus.Variant{}, errIfaceNotFound
	}
	prop, ok := m[name]
	if !ok {
		return dbus.Variant{}, errPropNotFound
	}
	return dbus.MakeVariant(prop.value), nil
}

// GetAll implements org.freedesktop.DBus.Properties.GetAll.
func (p *properties) GetAll(iface string) (map[string]dbus.Variant, *dbus.Error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	m, ok := p.m[iface]
	if !ok {
		return nil, errIfaceNotFound
	}
	out := make(map[string]dbus.Variant, len(m))
	for name, prop := range m {
		out[name] = dbus.MakeVariant(prop.value)
	}
	return out, nil
}

// Set implements org.freedesktop.DBus.Properties.Set.
func (p *properties) Set(iface, name string, v dbus.Variant) *dbus.Error {
	p.mu.Lock()
	defer p.mu.Unlock()
	m, ok := p.m[iface]
	if !ok {
		return errIfaceNotFound
	}
	prop, ok := m[name]
	if !ok {
		return errPropNotFound
	}
	if !prop.writable {
		return errReadOnly
	}
	if v.Signature() != dbus.SignatureOf(prop.value) {
		return errInvalidArg
	}
	if prop.callback != nil {
		if err := prop.callback(&propertyChange{iface: iface, name: name, value: v.Value()}); err != nil {
			return err
		}
	}
	prop.value = v.Value()
	if prop.emit == emitTrue {
		err := p.conn.Emit(p.path, "org.freedesktop.DBus.Properties.PropertiesChanged",
			iface, map[string]dbus.Variant{name: dbus.MakeVariant(prop.value)}, []string{})
		if err != nil {
			return dbus.MakeFailedError(err)
		}
	}
	return nil
}
