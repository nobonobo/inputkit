// Package hid is the transport layer of the inputkit
// engine: it moves HID reports between the app and devices
// on Windows (hid.dll) and on the web (WebHID), behind one
// API shaped after WebHID, the more constrained platform.
//
// The shape, in brief:
//
//   - Devices are live objects, not info records. Devices
//     returns the devices that are granted and currently
//     connected; RequestDevice runs the platform's grant
//     flow for new ones (the browser picker on the web, a
//     filter-matched registration on Windows, where picking
//     itself is the app's UI job). Apps that want their own
//     picker use the two-step form instead: Candidates
//     lists present devices without granting them, and
//     Device.Register grants the chosen one.
//   - Input is event-driven: set a handler with
//     Device.OnInputReport. There is no blocking read.
//   - Report IDs travel separately from report data, as in
//     WebHID: SendReport(reportID, data) takes data without
//     the ID byte, and input handlers receive it split out.
//     Backends add or strip the ID byte where the platform
//     wire format includes it.
//   - The layout story is Collections: a parsed field list
//     per report kind, at the information level WebHID
//     exposes (field order, sizes, usages, logical ranges).
//     Neither backend hands out raw descriptor bytes.
//
// A note on grants: on the web the browser stores grants
// per origin. On Windows the grant set is this package's
// in-memory registry of device identities; the app
// persists RegisteredIdentities and restores them with
// RegisterIdentity at startup. It is a UX mechanism, not a
// security boundary (see DESIGN.md).
package hid

import (
	"errors"
	"fmt"
	"sort"
	"sync"
)

var (
	// ErrUnsupported is returned on platforms that have no
	// backend yet.
	ErrUnsupported = errors.New("hid: not supported on this platform")

	// ErrUnavailable is returned when the platform backend
	// exists but its facility does not: on the web, a
	// browser (or context) without WebHID.
	ErrUnavailable = errors.New("hid: HID facility is not available in this environment")

	// ErrClosed is returned by operations on a device that
	// is not open.
	ErrClosed = errors.New("hid: device is not open")
)

// Filter narrows a RequestDevice call. A zero field matches
// anything; a device matches when it satisfies every
// nonzero field of at least one filter. With no filters at
// all, every device matches.
type Filter struct {
	VendorID  uint16
	ProductID uint16
	UsagePage uint16
	Usage     uint16
}

func (f Filter) matches(vendorID, productID, usagePage, usage uint16) bool {
	if f.VendorID != 0 && f.VendorID != vendorID {
		return false
	}
	if f.ProductID != 0 && f.ProductID != productID {
		return false
	}
	if f.UsagePage != 0 && f.UsagePage != usagePage {
		return false
	}
	if f.Usage != 0 && f.Usage != usage {
		return false
	}
	return true
}

func matchesFilters(filters []Filter, vendorID, productID, usagePage, usage uint16) bool {
	if len(filters) == 0 {
		return true
	}
	for _, f := range filters {
		if f.matches(vendorID, productID, usagePage, usage) {
			return true
		}
	}
	return false
}

// ReportKind identifies which report stream a Field
// belongs to.
type ReportKind int

const (
	Input ReportKind = iota
	Output
	Feature
)

func (k ReportKind) String() string {
	switch k {
	case Input:
		return "input"
	case Output:
		return "output"
	case Feature:
		return "feature"
	}
	return "unknown"
}

// Field is one value (or run of values) inside a report, in
// report order. BitOffset is measured within the report's
// data, excluding the report ID byte; a field occupies
// BitSize*Count bits starting there. When IsRange is set,
// the field's Count elements carry the consecutive usages
// UsageMin..UsageMax; otherwise every element carries
// Usage.
type Field struct {
	ReportID   uint8
	UsagePage  uint16
	Usage      uint16
	UsageMin   uint16
	UsageMax   uint16
	IsRange    bool
	BitOffset  int
	BitSize    int
	Count      int
	LogicalMin int32
	LogicalMax int32
	HasNull    bool
}

// Collection is a node of the device's layout tree: the
// fields of one HID collection, plus its children. On
// Windows the tree is flat (a single collection holding
// every field), because hid.dll's caps do not describe
// nesting; on the web it mirrors the device's collections.
type Collection struct {
	UsagePage uint16
	Usage     uint16
	Inputs    []Field
	Outputs   []Field
	Features  []Field
	Children  []Collection
}

// ByteLength returns the data length in bytes of the
// longest report of the given kind in this collection and
// its children, excluding the report ID byte.
func (c *Collection) ByteLength(kind ReportKind) int {
	bits := 0
	var fields []Field
	switch kind {
	case Input:
		fields = c.Inputs
	case Output:
		fields = c.Outputs
	case Feature:
		fields = c.Features
	}
	for _, f := range fields {
		if end := f.BitOffset + f.BitSize*f.Count; end > bits {
			bits = end
		}
	}
	for i := range c.Children {
		if n := c.Children[i].ByteLength(kind); n*8 > bits {
			bits = n * 8
		}
	}
	return (bits + 7) / 8
}

// identityFor builds a device's identity string from its
// IDs and a discriminator: the serial number when the
// device offers one, otherwise a platform instance token
// (on Windows, the instance segment of the device path;
// on the web, empty, where same-model devices without
// serials share an identity, as they do in WebHID itself).
func identityFor(vendorID, productID uint16, serial, discriminator string) string {
	base := fmt.Sprintf("%04x:%04x", vendorID, productID)
	switch {
	case serial != "":
		return base + "/" + serial
	case discriminator != "":
		return base + "/" + discriminator
	default:
		return base
	}
}

// The grant registry: identities of devices the app has
// registered (see the package notes). The Windows backend
// consults it in Devices; the web backend ignores it,
// because the browser keeps the real grant set.
var (
	grantsMu sync.Mutex
	grants   = map[string]bool{}
)

// RegisterIdentity adds a device identity to the grant
// registry. Apps restore persisted registrations at
// startup with this.
func RegisterIdentity(identity string) {
	grantsMu.Lock()
	defer grantsMu.Unlock()
	grants[identity] = true
}

// RegisteredIdentities returns the registered identities,
// sorted, for the app to persist.
func RegisteredIdentities() []string {
	grantsMu.Lock()
	defer grantsMu.Unlock()
	out := make([]string, 0, len(grants))
	for id := range grants {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func isRegistered(identity string) bool {
	grantsMu.Lock()
	defer grantsMu.Unlock()
	return grants[identity]
}

func unregisterIdentity(identity string) {
	grantsMu.Lock()
	defer grantsMu.Unlock()
	delete(grants, identity)
}

// InputReportHandler receives input reports from an open
// device. reportID is split out of data (0 when the device
// uses no report IDs). data is a fresh slice per report
// and safe to retain. The handler runs on a backend
// goroutine (Windows) or the JS event loop (web), never on
// the caller's goroutine; it should be quick and
// concurrency-safe.
type InputReportHandler func(reportID uint8, data []byte)

// Device is a single HID device: a top-level collection on
// a physical device. Obtain devices from Devices or
// RequestDevice (declared in the platform backends, with
// the semantics described in the package notes).
type Device struct {
	os *deviceOS

	vendorID     uint16
	productID    uint16
	release      uint16
	serial       string
	manufacturer string
	product      string
	usagePage    uint16
	usage        uint16
	identity     string

	mu      sync.Mutex
	handler InputReportHandler
	open    bool
}

// VendorID returns the device's USB vendor ID.
func (d *Device) VendorID() uint16 { return d.vendorID }

// ProductID returns the device's USB product ID.
func (d *Device) ProductID() uint16 { return d.productID }

// ReleaseNumber returns the device's release number
// (bcdDevice). Zero where the platform does not expose it.
func (d *Device) ReleaseNumber() uint16 { return d.release }

// SerialNumber returns the device's serial number, or ""
// when it has none (or the platform hides it).
func (d *Device) SerialNumber() string { return d.serial }

// Manufacturer returns the manufacturer string, or "".
// (WebHID does not expose one.)
func (d *Device) Manufacturer() string { return d.manufacturer }

// ProductName returns the product string.
func (d *Device) ProductName() string { return d.product }

// UsagePage returns the top-level collection's usage page.
func (d *Device) UsagePage() uint16 { return d.usagePage }

// Usage returns the top-level collection's usage.
func (d *Device) Usage() uint16 { return d.usage }

// Identity returns the device's identity string, the key
// the grant registry and app-side persistence use.
func (d *Device) Identity() string { return d.identity }

// Open opens the device for report I/O. Opening a device
// the OS claims (mice, keyboards on Windows) fails; the
// error is the platform's.
func (d *Device) Open() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.open {
		return nil
	}
	if err := d.os.open(); err != nil {
		return err
	}
	d.open = true
	return nil
}

// Close closes the device and stops input delivery.
func (d *Device) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.open {
		return nil
	}
	d.open = false
	return d.os.close()
}

// Opened reports whether the device is open.
func (d *Device) Opened() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.open
}

// Register adds the device to the grant set, so it shows
// up in Devices. It pairs with Candidates for picker-style
// grant flows: list candidates, let the user choose,
// register the chosen one. On the web the browser holds
// the grant itself, so Register only records the identity
// locally.
func (d *Device) Register() {
	RegisterIdentity(d.identity)
}

// Forget removes the device from the grant set: on Windows
// it unregisters the identity, on the web it also asks the
// browser to revoke the grant.
func (d *Device) Forget() error {
	if err := d.os.forget(); err != nil {
		return err
	}
	unregisterIdentity(d.identity)
	return nil
}

// OnInputReport sets (or, with nil, clears) the input
// report handler. Set it before or after Open; delivery
// starts at Open.
func (d *Device) OnInputReport(handler InputReportHandler) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.handler = handler
}

// deliverInput is called by backends for each input
// report, with the report ID already split out.
func (d *Device) deliverInput(reportID uint8, data []byte) {
	d.mu.Lock()
	handler := d.handler
	d.mu.Unlock()
	if handler != nil {
		handler(reportID, data)
	}
}

// SendReport sends an output report. data excludes the
// report ID byte; pass the ID separately (0 when the
// device uses no report IDs).
func (d *Device) SendReport(reportID uint8, data []byte) error {
	if !d.Opened() {
		return ErrClosed
	}
	return d.os.sendReport(reportID, data)
}

// SendFeatureReport sends a feature report. data excludes
// the report ID byte.
func (d *Device) SendFeatureReport(reportID uint8, data []byte) error {
	if !d.Opened() {
		return ErrClosed
	}
	return d.os.sendFeatureReport(reportID, data)
}

// ReceiveFeatureReport reads a feature report and returns
// its data, excluding the report ID byte.
func (d *Device) ReceiveFeatureReport(reportID uint8) ([]byte, error) {
	if !d.Opened() {
		return nil, ErrClosed
	}
	return d.os.receiveFeatureReport(reportID)
}

// Collections returns the device's layout tree. It is
// available whether or not the device is open.
func (d *Device) Collections() []Collection {
	return d.os.collections()
}
