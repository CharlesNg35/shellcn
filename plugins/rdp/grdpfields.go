package rdp

import (
	"reflect"
	"unsafe"

	"github.com/x90skysn3k/grdp/protocol/sec"
	"github.com/x90skysn3k/grdp/protocol/t125"
	"github.com/x90skysn3k/grdp/protocol/t125/gcc"
)

// grdp builds the client's connect data (channels, keyboard layout) and logon
// info (performance flags) in unexported fields with no setters. These
// accessors reach them by name; TestGrdpSettingsAreReachable fails if an
// upstream rename breaks one, instead of the setting silently not applying.

func mcsNetworkData(m *t125.MCSClient) *gcc.ClientNetworkData {
	p, _ := unexported[*gcc.ClientNetworkData](reflect.ValueOf(m).Elem(), "clientNetworkData")
	return p
}

func mcsCoreData(m *t125.MCSClient) *gcc.ClientCoreData {
	p, _ := unexported[*gcc.ClientCoreData](reflect.ValueOf(m).Elem(), "clientCoreData")
	return p
}

func secInfo(c *sec.Client) *sec.RDPInfo {
	layer := reflect.ValueOf(c).Elem().FieldByName("SEC")
	if !layer.IsValid() || layer.IsNil() {
		return nil
	}
	p, _ := unexported[*sec.RDPInfo](layer.Elem(), "info")
	return p
}

func unexported[T any](v reflect.Value, name string) (T, bool) {
	var zero T
	f := v.FieldByName(name)
	if !f.IsValid() || f.Type() != reflect.TypeFor[T]() {
		return zero, false
	}
	//nolint:gosec // copies the pointer held by a grdp field that has no accessor; the type is checked above.
	return *(*T)(unsafe.Pointer(f.UnsafeAddr())), true
}
